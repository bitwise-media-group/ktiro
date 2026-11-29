// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
)

// Signing modes of `ktiro template publish`, patchy-publish's two
// providers: keyless unless a KMS key is named.
const (
	signKeyless = "keyless"
	signKMS     = "kms"
)

// newPublishSigner builds the edge build's signer. Tests replace it: real
// keyless signing needs a GitHub Actions OIDC token and the public sigstore.
var newPublishSigner = func(ctx context.Context, mode, key string) (oci.Signer, error) {
	if mode == signKMS {
		return oci.NewKMSSigner(ctx, key)
	}
	return &oci.KeylessSigner{}, nil
}

// publishArgs are `ktiro template publish`'s flags.
type publishArgs struct {
	fromDir, repository, version, mode, revision, branch, source, sign, output string
	dryRun                                                                     bool
}

// newTemplatePublishCmd builds `ktiro template publish`: publish a template
// as a signed edge build, or promote its newest edge build to a release.
func newTemplatePublishCmd(opts *Options) *cobra.Command {
	var a publishArgs
	var of ociFlags
	cmd := &cobra.Command{
		Use: "publish --repository <registry>/templates/<name> --version X.Y.Z --mode edge|promote " +
			"[--from-dir <template> --revision <git-sha>] [--sign keyless|kms --key <uri>]",
		Short: "Publish a template as a signed OCI artifact, or promote an edge build to a release",
		Long: "Publish templates the way patchy-publish publishes ktiro's own artifacts.\n\n" +
			"--mode edge builds --from-dir (vendoring its baseline, as `ktiro template build` does),\n" +
			"packs it as a Flux OCI artifact annotated with --source and <branch>@sha1:<revision>, and\n" +
			"pushes it as X.Y.Z-edge.<UTC yyyymmddhhmmss>.g<revision:7>, the time being the commit's\n" +
			"(SOURCE_DATE_EPOCH, else now). Tags never move: one already on another digest is left\n" +
			"alone. The build is then signed unless it already carries a valid signature: keylessly\n" +
			"(Fulcio, with the job's GitHub Actions OIDC token, and Rekor) or with --sign kms --key.\n\n" +
			"--mode promote adds vX.Y.Z to the newest X.Y.Z-edge.* build, which must carry a valid\n" +
			"signature (and, with --revision, have been built from that commit). Nothing is signed:\n" +
			"the build already is. A vX.Y.Z already on that digest is left as it is; on another, the\n" +
			"promotion fails.\n\n" +
			"Keyless signatures are checked against --identity, by default this job's workflow\n" +
			"($GITHUB_SERVER_URL/$GITHUB_WORKFLOW_REF) as patchy-publish does, else ktiro's release\n" +
			"workflow on main. Registry credentials come from the docker credential store.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPublish(cmd.Context(), opts, &of, a)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&a.fromDir, "from-dir", "", "edge: the template source directory")
	fl.StringVar(&a.repository, "repository", "", "the template's repository, [oci://]<registry>/templates/<name>")
	fl.StringVar(&a.version, "version", "", "edge: the next release, X.Y.Z; promote: the release")
	fl.StringVar(&a.mode, "mode", "", "edge (publish a build) or promote (tag the newest edge build vX.Y.Z)")
	fl.StringVar(&a.revision, "revision", "", "the commit built (edge), or that the promoted build must be from")
	fl.StringVar(&a.branch, "branch", "main", "edge: the branch the revision is on, for its annotation")
	fl.StringVar(&a.source, "source", "", "edge: the source repository URL, for its annotation")
	fl.StringVar(&a.sign, "sign", "", "keyless (default) or kms, which needs --key gcpkms://… or awskms:///…")
	fl.BoolVar(&a.dryRun, "dry-run", false, "build, pack and resolve, but push, tag and sign nothing")
	fl.StringVarP(&a.output, "output", "o", "text", "text or json")
	of.register(cmd)
	return cmd
}

// check validates the flags, settling the signing mode.
func (a *publishArgs) check(of *ociFlags) error {
	switch {
	case a.repository == "" || a.version == "":
		return errors.New("--repository and --version are required")
	case a.output != "text" && a.output != "json":
		return fmt.Errorf("--output %q: want text or json", a.output)
	case a.sign == "" && of.key != "":
		a.sign = signKMS
	case a.sign == "":
		a.sign = signKeyless
	}
	switch {
	case a.sign != signKeyless && a.sign != signKMS:
		return fmt.Errorf("--sign %q: want keyless or kms", a.sign)
	case a.sign == signKMS && of.key == "":
		return errors.New("--sign kms needs --key gcpkms://… or awskms:///…")
	case a.sign == signKeyless && of.key != "":
		return errors.New("--key signs with a KMS key: drop --sign keyless, or pass --sign kms")
	}
	switch a.mode {
	case "edge":
		if a.fromDir == "" || a.revision == "" {
			return errors.New("--mode edge needs --from-dir and --revision")
		}
	case "promote":
		if a.fromDir != "" {
			return errors.New("--mode promote builds nothing; --from-dir is for --mode edge")
		}
	default:
		return fmt.Errorf("--mode %q: want edge or promote", a.mode)
	}
	return nil
}

// runPublish publishes or promotes, and reports.
func runPublish(ctx context.Context, opts *Options, of *ociFlags, a publishArgs) error {
	if err := a.check(of); err != nil {
		return errUsage(err)
	}
	repo, err := oci.ParseReference(a.repository)
	if err != nil {
		return errUsage(err)
	}
	if repo.Tag != "" || repo.Digest != "" {
		return errUsage(fmt.Errorf("--repository %s: name the repository; publishing picks the tags", a.repository))
	}
	p := &oci.Publisher{Client: of.client()}
	edgeDry := a.mode == "edge" && a.dryRun
	if !edgeDry {
		if of.identity == "" && of.identityRegexp == "" {
			of.identity = workflowIdentity()
		}
		if p.Verifier, err = of.verifier(ctx); err != nil {
			return err
		}
	}
	if a.mode == "edge" && !a.dryRun {
		if p.Signer, err = newPublishSigner(ctx, a.sign, of.key); err != nil {
			return err
		}
	}
	var res *oci.PublishResult
	if a.mode == "edge" {
		at, err := commitTime()
		if err != nil {
			return err
		}
		res, err = p.Edge(ctx, repo, oci.EdgeOptions{
			Dir: a.fromDir, Version: a.version, Revision: a.revision, Branch: a.branch, Source: a.source,
			Time: at, DryRun: a.dryRun,
		})
		if err != nil {
			return err
		}
	} else if res, err = p.Promote(ctx, repo, oci.PromoteOptions{
		Version: a.version, Revision: a.revision, DryRun: a.dryRun,
	}); err != nil {
		return err
	}
	return reportPublish(opts, res, a.output)
}

// workflowIdentity is the keyless identity this job signs as, when it runs
// in GitHub Actions: Fulcio names a job by https://github.com/<workflow
// ref>, which in a repository's own job is its workflow's (patchy-publish's
// certificateIdentity). Outside Actions it is empty, leaving the default.
func workflowIdentity() string {
	server, ref := os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_WORKFLOW_REF")
	if server == "" || ref == "" {
		return ""
	}
	return server + "/" + ref
}

// commitTime is SOURCE_DATE_EPOCH, the commit's time as reproducible builds
// and patchy take it, or now.
func commitTime() (time.Time, error) {
	epoch := os.Getenv("SOURCE_DATE_EPOCH")
	if epoch == "" {
		return time.Now(), nil
	}
	s, err := strconv.ParseInt(epoch, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("SOURCE_DATE_EPOCH %q: %w", epoch, err)
	}
	return time.Unix(s, 0), nil
}

// reportPublish writes the result: the digest and tags as text, or the
// whole result as JSON.
func reportPublish(opts *Options, res *oci.PublishResult, output string) error {
	if output == "json" {
		enc := json.NewEncoder(opts.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	_, _ = fmt.Fprintf(opts.Out, "%s@%s\n", res.Repository, res.Digest)
	for _, t := range res.Tags {
		_, _ = fmt.Fprintf(opts.Out, "%s\t%s:%s\n", t.Action, res.Repository, t.Tag)
		if t.Action == oci.ActionSkippedTagExists {
			_, _ = fmt.Fprintf(opts.ErrOut, "warning: %s:%s already points at %s; tags never move, so it was left "+
				"alone and nothing was signed\n", res.Repository, t.Tag, t.Digest)
		}
	}
	switch {
	case res.DryRun:
		_, _ = fmt.Fprintln(opts.ErrOut, "dry run: nothing pushed, tagged or signed")
	case res.Signed:
		_, _ = fmt.Fprintf(opts.ErrOut, "signed by %s\n", describe(res.Signature))
	case res.Signature != nil:
		_, _ = fmt.Fprintf(opts.ErrOut, "already signed by %s\n", describe(res.Signature))
	}
	return nil
}
