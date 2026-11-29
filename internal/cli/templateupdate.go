// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/template"
)

// baseDirHelp explains --base-dir.
const baseDirHelp = "the template version the target was rendered from, as a directory; needed with\n" +
	"--from-dir, and with --channel only for a target rendered from a directory (an OCI-rendered\n" +
	"target's base is pulled by the digest its lock records)"

// newTemplateUpdateCmd builds `ktiro template update`: three-way merge a
// newer template version into the repository, sourced from a local
// directory (--from-dir) or the signed OCI repository the lock records,
// following its channel.
func newTemplateUpdateCmd(opts *Options) *cobra.Command {
	var fromDir, baseDir, channel, refFlag, inputsFile string
	var acceptNewSigner bool
	var of ociFlags
	cmd := &cobra.Command{
		Use: "update [--from-dir <next> --base-dir <base> | [--channel <channel>] [--ref oci://<repo>] " +
			"[--accept-new-signer]] [--inputs <file>] [<target>]",
		Short: "Merge a newer template version into the rendered repository",
		Long: "Three-way merge the change from the template version <target> (default .) was rendered\n" +
			"from to a newer one. The base re-renders with the inputs in <target>'s " + template.LockPath + ",\n" +
			"the newer version with --inputs merged over them. Files only the template changed are\n" +
			"updated, files only <target> changed are kept, text files both changed are merged line by\n" +
			"line, and incompatible changes are left as conflicts (with git-style markers in text\n" +
			"files). Files the template does not produce are never touched.\n\n" +
			"Without --from-dir, the newer version is the newest signed release, on the channel the lock\n" +
			"records (or --channel, which is then recorded), of the repository the lock records (or\n" +
			"--ref, when the lock holds several templates or was rendered from a directory). Both\n" +
			"versions are verified against the signer the lock records, and only that signer: trust\n" +
			"flags that name another are an error, unless --accept-new-signer, which verifies the newer\n" +
			"version against them and records them.\n\n" +
			"An adopted template is refused: the repository is its baseline. The lock moves to the new\n" +
			"version either way; after a conflicted update its entry lists the conflicted paths until\n" +
			"they are resolved. Exits 3 on conflicts.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := targetArg(args)
			uopts, err := updateOptions(inputsFile)
			if err != nil {
				return err
			}
			if fromDir == "" {
				return ociUpdate(cmd.Context(), opts, &of, ociUpdateArgs{
					channel: channel, ref: refFlag, baseDir: baseDir, target: target, override: inputsFile != "",
					acceptNewSigner: acceptNewSigner,
				}, uopts)
			}
			switch {
			case refFlag != "" || acceptNewSigner:
				return errUsage(errors.New("--ref and --accept-new-signer update from an OCI repository, not --from-dir"))
			case baseDir == "":
				return errUsage(errors.New("--from-dir needs --base-dir, the version the target was rendered from"))
			}
			next := template.DirSource{Dir: fromDir}
			entry, err := lockedEntry(cmd.Context(), next, target)
			if err != nil {
				return err
			}
			res, err := template.Update(cmd.Context(), template.DirSource{Dir: baseDir}, next, entry.Inputs, target,
				uopts...)
			if err != nil {
				return inputsHint(err)
			}
			return reportUpdate(opts, res, target)
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "update from the template source in this directory")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", baseDirHelp)
	cmd.Flags().StringVar(&channel, "channel", "", "update to the newest release on this channel, edge or stable, "+
		"and record it\n(default the channel the lock records)")
	cmd.Flags().StringVar(&refFlag, "ref", "", "the template's repository, oci://<registry>/<path> (default the "+
		"lock's source)")
	cmd.Flags().BoolVar(&acceptNewSigner, "accept-new-signer", false, "verify the newer version against the trust "+
		"flags instead of the signer\nthe lock records, and record them")
	cmd.Flags().StringVar(&inputsFile, "inputs", "", inputsHelp)
	of.register(cmd)
	cmd.MarkFlagsMutuallyExclusive("from-dir", "channel")
	return cmd
}

// reportUpdate lists what an update did and turns conflicts into
// ExitConflict.
func reportUpdate(opts *Options, res *template.Result, target string) error {
	for _, f := range res.Files {
		if f.Action != template.ActionUnchanged {
			_, _ = fmt.Fprintf(opts.Out, "%s\t%s\n", f.Action, f.Path)
		}
	}
	summarize(opts.ErrOut, res, "")
	if !res.Clean {
		return &exitError{
			err:  fmt.Errorf("%w: %d in %s", ErrConflict, len(res.Conflicts()), target),
			code: ExitConflict,
		}
	}
	return nil
}

// ociUpdateArgs are an OCI update's inputs.
type ociUpdateArgs struct {
	channel, ref, baseDir, target string
	override                      bool // --inputs was given
	acceptNewSigner               bool
}

// ociUpdate updates from an OCI repository: next is the channel's newest
// release of the locked repository, base the artifact the lock's digest
// names, both verified against the locked signer.
func ociUpdate(ctx context.Context, opts *Options, of *ociFlags, a ociUpdateArgs,
	uopts []template.UpdateOption) error {
	if a.channel != "" {
		if _, err := oci.ParseChannel(a.channel); err != nil {
			return errUsage(err)
		}
	}
	lock, err := template.ReadLock(a.target)
	if err != nil {
		return err
	}
	entry, ref, err := lockedOCIEntry(lock, a.ref, a.target)
	if err != nil {
		return err
	}
	if entry.Adopted {
		return &template.AdoptedError{Name: entry.Name}
	}
	ch, err := updateChannel(a.channel, entry, a.target)
	if err != nil {
		return err
	}
	trust, err := updateTrust(of, entry, a.acceptNewSigner, a.target)
	if err != nil {
		return err
	}
	base, err := updateBase(ctx, of, entry, trust, a.baseDir, a.target)
	if err != nil {
		return err
	}
	v, err := of.verifierFor(ctx, trust)
	if err != nil {
		return err
	}
	next := recordingSource{OCISource: &oci.OCISource{Ref: ref, Channel: ch, Verifier: v, Client: of.client()},
		trust: trust}
	r, err := next.Resolve(ctx)
	if err != nil {
		return err
	}
	unchanged := entry.Trust != nil && *entry.Trust == trust && entry.Channel == string(ch)
	if r.Descriptor.Digest.String() == entry.Digest && unchanged && !a.override {
		_, _ = fmt.Fprintf(opts.ErrOut, "%s is already at %s's newest release, %s (%s)\n", entry.Name, ch, r.Version,
			entry.Digest)
		return nil
	}
	res, err := template.Update(ctx, base, next, entry.Inputs, a.target, uopts...)
	if errors.Is(err, oci.ErrUnverified) && !a.acceptNewSigner && entry.Trust != nil {
		return fmt.Errorf("%w; %s holds %s to %s alone: if the template's signer has changed, pass "+
			"--accept-new-signer with the new signer's --identity and --issuer, or --key", err, template.LockPath,
			entry.Name, entry.Trust)
	}
	if err != nil {
		return inputsHint(err)
	}
	return reportUpdate(opts, res, a.target)
}

// updateBase is the version the target was rendered from: --base-dir, or
// the artifact the lock's digest names, verified against the locked signer
// (or, for an entry that records none, trust).
func updateBase(ctx context.Context, of *ociFlags, entry template.LockEntry, trust template.Trust,
	baseDir, target string) (template.Source, error) {
	switch {
	case baseDir != "":
		return template.DirSource{Dir: baseDir}, nil
	case !strings.HasPrefix(entry.Source, oci.Scheme):
		return nil, fmt.Errorf("%s: template %s was rendered from %s, which has no OCI base to re-render: pass "+
			"the version it was rendered from with --base-dir <dir>", target, entry.Name, entry.Source)
	}
	if entry.Trust != nil {
		trust = *entry.Trust
	}
	v, err := of.verifierFor(ctx, trust)
	if err != nil {
		return nil, err
	}
	return &oci.OCISource{Ref: entry.Source, Digest: entry.Digest, Version: entry.Version, Verifier: v,
		Client: of.client()}, nil
}

// updateChannel is the channel to update on: --channel, or the locked one.
func updateChannel(flag string, entry template.LockEntry, target string) (oci.Channel, error) {
	if flag == "" {
		flag = entry.Channel
	}
	if flag == "" {
		return "", errUsage(fmt.Errorf("%s: template %s records no channel (it was rendered from %s by tag, "+
			"digest or directory): pass --channel edge or stable", target, entry.Name, entry.Source))
	}
	ch, err := oci.ParseChannel(flag)
	if err != nil {
		return "", errUsage(err)
	}
	return ch, nil
}

// updateTrust is the signer the next version must be signed by: the
// locked one, unless --accept-new-signer replaces it with the flags'. Trust
// flags that differ from the lock without it are an error.
func updateTrust(of *ociFlags, entry template.LockEntry, accept bool, target string) (template.Trust, error) {
	switch {
	case accept && !of.trustGiven():
		return template.Trust{}, errUsage(errors.New("--accept-new-signer needs the new signer: --identity or " +
			"--identity-regexp with --issuer or --issuer-regexp, or --key"))
	case accept, entry.Trust == nil:
		return of.trust(), nil
	case of.trustGiven() && of.trust() != *entry.Trust:
		return template.Trust{}, fmt.Errorf("%s: the trust flags name %s, but %s holds %s to %s: pass "+
			"--accept-new-signer to trust the new signer", target, of.trust(), template.LockPath, entry.Name,
			entry.Trust)
	}
	return *entry.Trust, nil
}

// lockedOCIEntry picks the lock entry an OCI update moves, and the
// repository to resolve the channel in: --ref's, or the entry's own source.
func lockedOCIEntry(lock *template.Lock, refFlag, target string) (template.LockEntry, string, error) {
	if len(lock.Templates) == 0 {
		return template.LockEntry{}, "", fmt.Errorf("%s has no %s: render a template into it first", target,
			template.LockPath)
	}
	if refFlag != "" {
		ref, err := oci.ParseReference(refFlag)
		if err != nil {
			return template.LockEntry{}, "", errUsage(err)
		}
		for _, e := range lock.Templates {
			if e.Source == ref.Source() {
				return e, refFlag, nil
			}
		}
		if len(lock.Templates) == 1 {
			return lock.Templates[0], refFlag, nil
		}
		return template.LockEntry{}, "", fmt.Errorf("%s locks no template from %s", target, ref.Source())
	}
	if len(lock.Templates) > 1 {
		return template.LockEntry{}, "", errUsage(fmt.Errorf("%s locks %d templates: pick one with --ref "+
			"oci://<registry>/<path>", target, len(lock.Templates)))
	}
	e := lock.Templates[0]
	if !strings.HasPrefix(e.Source, oci.Scheme) {
		return template.LockEntry{}, "", fmt.Errorf("%s: template %s was rendered from %s, not an OCI repository: "+
			"update it with --from-dir <next> --base-dir <base>, or move it onto a published version with "+
			"--ref oci://<registry>/<path> --channel <channel> --base-dir <the version it was rendered from>",
			target, e.Name, e.Source)
	}
	return e, e.Source, nil
}
