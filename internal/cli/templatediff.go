// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// newTemplateDiffCmd builds `ktiro template diff`: show what updating to a
// newer template version would change.
func newTemplateDiffCmd(opts *Options) *cobra.Command {
	var fromDir, baseDir, inputsFile string
	cmd := &cobra.Command{
		Use:   "diff --from-dir <next> [--base-dir <base>] [--inputs <file>] [<target>]",
		Short: "Show what updating the rendered template would change",
		Long: "Show, as a unified diff, what `ktiro template update` would do to <target> (default .),\n" +
			"without writing anything. The template is rendered with the inputs in <target>'s\n" +
			template.LockPath + ", with --inputs merged over them for the newer version.\n\n" +
			"With --base-dir, the diff is the three-way update from base to next, conflicts\n" +
			"included. Without it, the diff is how <target> differs from a fresh render of next.\n\n" +
			"For a template <target> adopted (`ktiro template adopt`), it instead checks that <target>\n" +
			"still matches the render byte for byte on every rendered path, lists the paths that\n" +
			"differ, and fails if any do, so CI can call it.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if fromDir == "" {
				return errUsage(errors.New("--from-dir is required"))
			}
			uopts, err := updateOptions(inputsFile)
			if err != nil {
				return err
			}
			target := targetArg(args)
			next := template.DirSource{Dir: fromDir}
			entry, err := lockedEntry(cmd.Context(), next, target)
			if err != nil {
				return err
			}
			if entry.Adopted {
				return adoptedDiff(cmd, opts, next, entry, inputsFile, target)
			}
			in := entry.Inputs
			var base template.Source
			if baseDir != "" {
				base = template.DirSource{Dir: baseDir}
			}
			res, err := template.Plan(cmd.Context(), base, next, in, target, uopts...)
			if err != nil {
				return inputsHint(err)
			}
			if err := res.WriteDiff(opts.Out); err != nil {
				return err
			}
			summarize(opts.ErrOut, res, "would be")
			return nil
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "the newer template version's directory")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", "the template version the target was rendered from")
	cmd.Flags().StringVar(&inputsFile, "inputs", "", inputsHelp)
	return cmd
}

// adoptedDiff checks an adopted target against a render of next, with
// --inputs merged over the locked inputs.
func adoptedDiff(cmd *cobra.Command, opts *Options, next template.Source, entry template.LockEntry,
	inputsFile, target string) error {
	in := entry.Inputs
	if inputsFile != "" {
		override, err := template.ReadInputs(inputsFile)
		if err != nil {
			return err
		}
		in = template.MergeInputs(in, override)
	}
	a, err := template.CheckAdoption(cmd.Context(), next, in, target)
	if err != nil {
		return err
	}
	reportAdoption(opts, a)
	if err := a.Err(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(opts.ErrOut, "%s is adopted: %s matches %s@%s on all %d rendered paths\n", entry.Name, target,
		a.Entry.Name, a.Entry.Version, a.Files)
	return nil
}
