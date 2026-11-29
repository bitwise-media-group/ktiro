// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
)

// newTemplateBuildCmd builds `ktiro template build`: make the tree a
// template's OCI artifact packages, with its baseline vendored.
func newTemplateBuildCmd(opts *Options) *cobra.Command {
	var fromDir, out string
	cmd := &cobra.Command{
		Use:   "build --from-dir <template> --out <dir>",
		Short: "Build the tree a template's OCI artifact packages, vendoring its baseline",
		Long: "Copy the template in --from-dir (template.yaml, files/ and what lies beside them, such as\n" +
			"the README, CHANGELOG and examples) into --out, which must be empty or absent, and vendor\n" +
			"the manifest's baseline {git, ref} into baseline/: a shallow fetch of exactly that tag or\n" +
			"branch (a commit SHA fetches the history), in process, with no git installation needed.\n" +
			"Only regular files are kept; the baseline's symlinks and submodules are dropped and listed.\n" +
			"The result is what `ktiro template publish` packages; it is loaded as a template before\n" +
			"the command succeeds, and its tree digest is printed.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if fromDir == "" || out == "" {
				return errUsage(errors.New("--from-dir and --out are required"))
			}
			res, err := oci.Build(cmd.Context(), fromDir, out, nil)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(opts.Out, res.Digest)
			baseline := "no baseline"
			if res.Baseline != nil {
				baseline = "baseline " + res.Baseline.Git + "@" + res.Baseline.Ref
			}
			if res.Commit != "" {
				baseline += " (" + res.Commit + ")"
			}
			for _, d := range res.Dropped {
				_, _ = fmt.Fprintf(opts.ErrOut, "dropped baseline/%s: not a regular file\n", d)
			}
			_, _ = fmt.Fprintf(opts.ErrOut, "built %s@%s with %s into %s\n", res.Name, res.Version, baseline, out)
			return nil
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "the template source directory, holding template.yaml")
	cmd.Flags().StringVar(&out, "out", "", "the directory to build into")
	return cmd
}
