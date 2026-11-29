// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"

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
			"included. Without it, the diff is how <target> differs from a fresh render of next.",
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
			in, err := lockedInputs(cmd.Context(), next, target)
			if err != nil {
				return err
			}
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
