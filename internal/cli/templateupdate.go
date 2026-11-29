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
// directory (--from-dir) or a release channel (--channel).
func newTemplateUpdateCmd(opts *Options) *cobra.Command {
	var fromDir, baseDir, channel, refFlag, inputsFile string
	var of ociFlags
	cmd := &cobra.Command{
		Use: "update (--from-dir <next> --base-dir <base> | --channel <channel> [--ref oci://<repo>]) " +
			"[--inputs <file>] [<target>]",
		Short: "Merge a newer template version into the rendered repository",
		Long: "Three-way merge the change from the template version <target> (default .) was rendered\n" +
			"from to a newer one. The base re-renders with the inputs in <target>'s " + template.LockPath + ",\n" +
			"the newer version with --inputs merged over them. Files only the template changed are\n" +
			"updated, files only <target> changed are kept, text files both changed are merged line by\n" +
			"line, and incompatible changes are left as conflicts (with git-style markers in text\n" +
			"files). Files the template does not produce are never touched.\n\n" +
			"--channel edge|stable updates to the channel's newest signed release of the repository\n" +
			"the lock records (or --ref, when the lock holds several templates or was rendered from a\n" +
			"directory). Both versions are verified before use, as `ktiro template verify` does.\n\n" +
			"The lock moves to the new version either way; after a conflicted update its entry\n" +
			"lists the conflicted paths until they are resolved. Exits 3 on conflicts.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := targetArg(args)
			uopts, err := updateOptions(inputsFile)
			if err != nil {
				return err
			}
			if channel != "" {
				return channelUpdate(cmd.Context(), opts, &of, channelUpdateArgs{
					channel: channel, ref: refFlag, baseDir: baseDir, target: target, override: inputsFile != "",
				}, uopts)
			}
			switch {
			case refFlag != "":
				return errUsage(errors.New("--ref picks the repository --channel updates from; it needs --channel"))
			case fromDir == "":
				return errUsage(errors.New("one of --from-dir or --channel is required"))
			case baseDir == "":
				return errUsage(errors.New("--from-dir needs --base-dir, the version the target was rendered from"))
			}
			next := template.DirSource{Dir: fromDir}
			in, err := lockedInputs(cmd.Context(), next, target)
			if err != nil {
				return err
			}
			res, err := template.Update(cmd.Context(), template.DirSource{Dir: baseDir}, next, in, target, uopts...)
			if err != nil {
				return inputsHint(err)
			}
			return reportUpdate(opts, res, target)
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "update from the template source in this directory")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", baseDirHelp)
	cmd.Flags().StringVar(&channel, "channel", "", "update to the newest release on this channel: edge or stable")
	cmd.Flags().StringVar(&refFlag, "ref", "", "with --channel, the template's repository, oci://<registry>/<path>")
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

// channelUpdateArgs are update --channel's inputs.
type channelUpdateArgs struct {
	channel, ref, baseDir, target string
	override                      bool // --inputs was given
}

// channelUpdate runs update --channel: next is the channel's newest release
// of the locked repository, base the artifact the lock's digest names.
func channelUpdate(ctx context.Context, opts *Options, of *ociFlags, a channelUpdateArgs,
	uopts []template.UpdateOption) error {
	ch, err := oci.ParseChannel(a.channel)
	if err != nil {
		return errUsage(err)
	}
	lock, err := template.ReadLock(a.target)
	if err != nil {
		return err
	}
	entry, ref, err := lockedOCIEntry(lock, a.ref, a.target)
	if err != nil {
		return err
	}
	verifier, err := of.verifier(ctx)
	if err != nil {
		return err
	}
	client := of.client()
	var base template.Source
	switch {
	case a.baseDir != "":
		base = template.DirSource{Dir: a.baseDir}
	case strings.HasPrefix(entry.Source, oci.Scheme):
		base = &oci.OCISource{Ref: entry.Source, Digest: entry.Digest, Version: entry.Version, Verifier: verifier,
			Client: client}
	default:
		return fmt.Errorf("%s: template %s was rendered from %s, which has no OCI base to re-render: pass the "+
			"version it was rendered from with --base-dir <dir>", a.target, entry.Name, entry.Source)
	}
	next := &oci.OCISource{Ref: ref, Channel: ch, Verifier: verifier, Client: client}
	r, err := next.Resolve(ctx)
	if err != nil {
		return err
	}
	if r.Descriptor.Digest.String() == entry.Digest && !a.override {
		_, _ = fmt.Fprintf(opts.ErrOut, "%s is already at %s's newest release, %s (%s)\n", entry.Name, ch, r.Version,
			entry.Digest)
		return nil
	}
	res, err := template.Update(ctx, base, next, entry.Inputs, a.target, uopts...)
	if err != nil {
		return inputsHint(err)
	}
	return reportUpdate(opts, res, a.target)
}

// lockedOCIEntry picks the lock entry update --channel moves, and the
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
			"name the repository to update from with --ref oci://<registry>/<path>, and the version it was "+
			"rendered from with --base-dir <dir>", target, e.Name, e.Source)
	}
	return e, e.Source, nil
}
