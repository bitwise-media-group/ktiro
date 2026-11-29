// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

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
// render, diff and update --from-dir work against template directories
// (M1). The oci-client agent adds pull, verify and update --channel, and the
// template-publish agent adds build, in M2; they plug in through
// template.Source, which a directory satisfies today.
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
	)
	return cmd
}

// newTemplateRenderCmd builds `ktiro template render`: render a template
// with the given inputs and write .ktiro/template.lock.
func newTemplateRenderCmd(opts *Options) *cobra.Command {
	var fromDir, inputsFile, out string
	cmd := &cobra.Command{
		Use:   "render --from-dir <template> [--inputs <file>] --out <dir>",
		Short: "Render a template into a directory and record it in .ktiro/template.lock",
		Long: "Render the template in --from-dir with the inputs in --inputs (YAML or JSON, validated\n" +
			"against the template's inputs schema) into --out, and record the template's name,\n" +
			"version, digest and inputs in --out's " + template.LockPath + ". Files already in --out\n" +
			"that the template does not produce are left alone.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if fromDir == "" || out == "" {
				return errUsage(errors.New("--from-dir and --out are required"))
			}
			in := template.Inputs{}
			if inputsFile != "" {
				var err error
				if in, err = template.ReadInputs(inputsFile); err != nil {
					return err
				}
			}
			r, err := template.Render(cmd.Context(), template.DirSource{Dir: fromDir}, in)
			if err != nil {
				return err
			}
			if err := r.Write(out); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(opts.ErrOut, "rendered %s@%s (%s) into %s: %d files\n", r.Entry.Name,
				r.Entry.Version, r.Entry.Digest, out, len(r.Files))
			return nil
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "the template directory, holding template.yaml")
	cmd.Flags().StringVar(&inputsFile, "inputs", "", "the inputs document, YAML or JSON")
	cmd.Flags().StringVar(&out, "out", "", "the directory to render into")
	return cmd
}

// baseDirHelp explains --base-dir until the OCI client can resolve the base.
const baseDirHelp = "the template version the target was rendered from; until M2 resolves it from\n" +
	"the lock's digest over OCI, pass it as a directory"

// newTemplateDiffCmd builds `ktiro template diff`: show what updating to a
// newer template version would change.
func newTemplateDiffCmd(opts *Options) *cobra.Command {
	var fromDir, baseDir string
	cmd := &cobra.Command{
		Use:   "diff --from-dir <next> [--base-dir <base>] [<target>]",
		Short: "Show what updating the rendered template would change",
		Long: "Show, as a unified diff, what `ktiro template update` would do to <target> (default .),\n" +
			"without writing anything. The template is rendered with the inputs in <target>'s\n" +
			template.LockPath + ".\n\n" +
			"With --base-dir, the diff is the three-way update from base to next, conflicts\n" +
			"included. Without it, the diff is how <target> differs from a fresh render of next.\n\n" +
			"--base-dir is " + baseDirHelp + ".",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if fromDir == "" {
				return errUsage(errors.New("--from-dir is required"))
			}
			target := targetArg(args)
			next := template.DirSource{Dir: fromDir}
			in, err := lockedInputs(cmd.Context(), next, target)
			if err != nil {
				return err
			}
			var base template.Source
			if baseDir != "" {
				base = template.DirSource{Dir: baseDir}
			}
			res, err := template.Plan(cmd.Context(), base, next, in, target)
			if err != nil {
				return err
			}
			if err := res.WriteDiff(opts.Out); err != nil {
				return err
			}
			summarize(opts.ErrOut, res, "would be")
			return nil
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "the newer template version's directory")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", baseDirHelp)
	return cmd
}

// newTemplateUpdateCmd builds `ktiro template update`: three-way merge a
// newer template version into the repository, sourced from a local
// directory (--from-dir, M1) or a release channel (--channel, M2).
func newTemplateUpdateCmd(opts *Options) *cobra.Command {
	var fromDir, baseDir, channel string
	cmd := &cobra.Command{
		Use:   "update (--from-dir <next> --base-dir <base> | --channel <channel>) [<target>]",
		Short: "Merge a newer template version into the rendered repository",
		Long: "Three-way merge the change from the template version <target> (default .) was rendered\n" +
			"from to a newer one, re-rendering both with the inputs in <target>'s " + template.LockPath + ".\n" +
			"Files only the template changed are updated, files only <target> changed are kept, text\n" +
			"files both changed are merged line by line, and incompatible changes are left as\n" +
			"conflicts (with git-style markers in text files). Files the template does not produce\n" +
			"are never touched.\n\n" +
			"The lock moves to the new version either way; after a conflicted update its entry\n" +
			"lists the conflicted paths until they are resolved. Exits 3 on conflicts.\n\n" +
			"--base-dir is " + baseDirHelp + ".",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case channel != "":
				return opts.notImplemented(cmd, "M2")
			case fromDir == "":
				return errUsage(errors.New("one of --from-dir or --channel is required"))
			case baseDir == "":
				return errUsage(errors.New("--from-dir needs --base-dir until M2 resolves the base from the lock"))
			}
			target := targetArg(args)
			next := template.DirSource{Dir: fromDir}
			in, err := lockedInputs(cmd.Context(), next, target)
			if err != nil {
				return err
			}
			res, err := template.Update(cmd.Context(), template.DirSource{Dir: baseDir}, next, in, target)
			if err != nil {
				return err
			}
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
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "update from the template source in this directory")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", baseDirHelp)
	cmd.Flags().StringVar(&channel, "channel", "", "update to the newest release on this channel: edge or stable")
	cmd.MarkFlagsMutuallyExclusive("from-dir", "channel")
	return cmd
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

// newTemplatePullCmd builds `ktiro template pull`: fetch a template's OCI
// artifact by channel or digest.
func newTemplatePullCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "pull",
		Short: "Pull a template's OCI artifact",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}

// newTemplateVerifyCmd builds `ktiro template verify`: check a template
// artifact's sigstore bundle against ktiro's release identity.
func newTemplateVerifyCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Verify a template artifact's signature",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}

// newTemplateBuildCmd builds `ktiro template build`: package a template
// source directory, with its vendored baseline, as an OCI artifact.
func newTemplateBuildCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "build",
		Short: "Package a template source directory as an OCI artifact",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M2")
		},
	}
}
