// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/template"
)

// ExitConflict reports a template update that left conflicts to resolve. It
// lives beside the command that returns it rather than with the generic
// codes in root.go.
const ExitConflict = 3

// ErrConflict is returned, wrapped, by `ktiro template update` when the
// three-way merge left conflicts in the target. Match it with errors.Is; the
// error's ExitCode method returns ExitConflict.
var ErrConflict = errors.New("template update left conflicts to resolve")

// exitError is an error that asks for a specific process exit code.
type exitError struct {
	err  error
	code int
}

func (e *exitError) Error() string { return e.err.Error() }

func (e *exitError) Unwrap() error { return e.err }

// ExitCode is the process exit code the error asks for.
func (e *exitError) ExitCode() int { return e.code }

// newTemplateCmd builds the `ktiro template` group: render templates into a
// repository, keep the repository current with new template versions, and
// pull, verify and build the signed OCI artifacts templates ship as.
//
// render, diff and update --from-dir work against template directories;
// update --channel, pull and verify against signed OCI artifacts
// (internal/oci), and build makes the tree an artifact packages.
func newTemplateCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Render, update, pull, verify and build ktiro templates",
	}
	cmd.AddCommand(
		newTemplateRenderCmd(opts),
		newTemplateDiffCmd(opts),
		newTemplateUpdateCmd(opts),
		newTemplatePullCmd(opts),
		newTemplateVerifyCmd(opts),
		newTemplateBuildCmd(opts),
		newTemplatePublishCmd(opts),
	)
	return cmd
}

// pickFlags adds --channel, --tag and --digest, which pick one artifact.
func pickFlags(cmd *cobra.Command, channel, tag, digest *string) {
	cmd.Flags().StringVar(channel, "channel", "", "the channel's newest release: edge or stable")
	cmd.Flags().StringVar(tag, "tag", "", "the artifact's tag")
	cmd.Flags().StringVar(digest, "digest", "", "the artifact's manifest digest, sha256:<hex>")
	cmd.MarkFlagsMutuallyExclusive("channel", "tag", "digest")
}

// inputsHelp explains --inputs on diff and update.
const inputsHelp = "inputs for the newer version, YAML or JSON, deep-merged over the locked inputs\n" +
	"(objects merge, scalars and lists replace): a new required input, or a changed value"

// updateOptions reads --inputs into the engine's override option.
func updateOptions(inputsFile string) ([]template.UpdateOption, error) {
	if inputsFile == "" {
		return nil, nil
	}
	in, err := template.ReadInputs(inputsFile)
	if err != nil {
		return nil, err
	}
	return []template.UpdateOption{template.WithInputs(in)}, nil
}

// inputsHint adds the way out to an error about the next version's inputs.
func inputsHint(err error) error {
	if _, ok := errors.AsType[*template.NextInputsError](err); ok {
		return fmt.Errorf("%w; pass the new or changed inputs with --inputs <file>, merged over the inputs in %s",
			err, template.LockPath)
	}
	return err
}

// targetArg is the optional target directory argument, "." by default.
func targetArg(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	return "."
}

// lockedInputs returns the inputs target's lock recorded for the template
// in next.
func lockedInputs(ctx context.Context, next template.Source, target string) (template.Inputs, error) {
	t, err := template.Load(ctx, next)
	if err != nil {
		return nil, err
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		return nil, err
	}
	name := t.Manifest.Metadata.Name
	e, ok := lock.Entry(name)
	if !ok {
		return nil, fmt.Errorf("%s has no %s entry for template %s: render it first", target, template.LockPath, name)
	}
	return e.Inputs, nil
}

// summarize narrates a result's changes and conflicts to w.
func summarize(w io.Writer, res *template.Result, tense string) {
	counts := map[template.Action]int{}
	for _, f := range res.Files {
		counts[f.Action]++
		if f.Action == template.ActionConflict {
			_, _ = fmt.Fprintf(w, "conflict: %s: %s\n", f.Path, f.Reason)
		}
	}
	verb := "updated"
	if tense != "" {
		verb = tense + " updated"
	}
	_, _ = fmt.Fprintf(w, "%s %s to %s: %d added, %d modified, %d deleted, %d conflicts, %d unchanged\n",
		res.Entry.Name, verb, res.Entry.Version, counts[template.ActionAdded], counts[template.ActionModified],
		counts[template.ActionDeleted], counts[template.ActionConflict], counts[template.ActionUnchanged])
}

// ociFlags are the registry and trust flags of the commands that read
// template artifacts.
type ociFlags struct {
	identity, identityRegexp string
	issuer, issuerRegexp     string
	key, trustedRoot         string
	plainHTTP                bool
}

// register adds the flags to cmd.
func (f *ociFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.identity, "identity", "", "the exact certificate identity to trust (keyless), e.g.\n"+
		"https://github.com/<org>/<repo>/.github/workflows/release.yaml@refs/heads/main")
	fl.StringVar(&f.identityRegexp, "identity-regexp", "", "a regexp the certificate identity must match "+
		"(keyless; default ktiro's release\nworkflow on main, "+oci.DefaultSubjectRegexp+")")
	fl.StringVar(&f.issuer, "issuer", "", "the exact OIDC issuer to trust (keyless; default "+oci.GitHubIssuer+")")
	fl.StringVar(&f.issuerRegexp, "issuer-regexp", "", "a regexp the OIDC issuer must match (keyless)")
	fl.StringVar(&f.key, "key", "", "verify against this key instead of an identity: gcpkms://…, awskms:///… "+
		"or a PEM\npublic key file (clusters that sign with a KMS key)")
	fl.StringVar(&f.trustedRoot, "trusted-root", "", "a sigstore trusted_root.json to verify keyless "+
		"signatures against,\ninstead of the public-good instance's (fetched through TUF)")
	fl.BoolVar(&f.plainHTTP, "plain-http", false, "talk plain HTTP to the registry (a local registry only)")
	cmd.MarkFlagsMutuallyExclusive("identity", "identity-regexp")
	cmd.MarkFlagsMutuallyExclusive("issuer", "issuer-regexp")
	for _, keyless := range []string{"identity", "identity-regexp", "issuer", "issuer-regexp", "trusted-root"} {
		cmd.MarkFlagsMutuallyExclusive("key", keyless)
	}
}

// identity is the keyless identity the flags ask for, defaulting each half
// to ktiro's release workflow and GitHub's issuer.
func (f *ociFlags) identityFromFlags() oci.Identity {
	id := oci.DefaultIdentity()
	if f.identity != "" || f.identityRegexp != "" {
		id.Subject, id.SubjectRegexp = f.identity, f.identityRegexp
	}
	if f.issuer != "" || f.issuerRegexp != "" {
		id.Issuer, id.IssuerRegexp = f.issuer, f.issuerRegexp
	}
	return id
}

// verifier builds the verifier the flags ask for.
func (f *ociFlags) verifier(ctx context.Context) (oci.Verifier, error) {
	if f.key != "" {
		pub, err := oci.LoadPublicKey(ctx, f.key)
		if err != nil {
			return nil, err
		}
		return &oci.KeyVerifier{PublicKey: pub}, nil
	}
	v := oci.NewKeylessVerifier(f.identityFromFlags())
	if f.trustedRoot != "" {
		tr, err := root.NewTrustedRootFromPath(f.trustedRoot)
		if err != nil {
			return nil, fmt.Errorf("--trusted-root: %w", err)
		}
		v.TrustedMaterial = tr
	}
	return v, nil
}

// source builds a verified OCI source for ref, picked by channel, tag or
// digest (at most one, or none when ref carries a tag or digest).
func (f *ociFlags) source(ctx context.Context, ref, channel, tag, digest string) (*oci.OCISource, error) {
	var ch oci.Channel
	if channel != "" {
		var err error
		if ch, err = oci.ParseChannel(channel); err != nil {
			return nil, errUsage(err)
		}
	}
	verifier, err := f.verifier(ctx)
	if err != nil {
		return nil, err
	}
	return &oci.OCISource{Ref: ref, Channel: ch, Tag: tag, Digest: digest, Verifier: verifier, Client: f.client()},
		nil
}

// client builds the registry client the flags ask for.
func (f *ociFlags) client() *oci.Client {
	return &oci.Client{PlainHTTP: f.plainHTTP}
}

// describe names a verified signature for narration.
func describe(sig *oci.Signature) string {
	if sig.Issuer == "" {
		return sig.Identity
	}
	return sig.Identity + " (" + sig.Issuer + ")"
}
