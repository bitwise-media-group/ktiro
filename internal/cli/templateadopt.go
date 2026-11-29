// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// newTemplateAdoptCmd builds `ktiro template adopt`: record that a
// repository is a template's baseline, after checking it matches a render
// byte for byte.
func newTemplateAdoptCmd(opts *Options) *cobra.Command {
	var fromDir, refFlag, channel, tag, digest, inputsFile string
	var dryRun bool
	var of ociFlags
	cmd := &cobra.Command{
		Use: "adopt (--from-dir <template> | --ref <oci-ref> [--channel <channel> | --tag <tag> | " +
			"--digest <digest>]) --inputs <file> [--dry-run] [<target>]",
		Short: "Record that a repository is a template's baseline, after checking it matches a render",
		Long: "For a repository that is a template's baseline rather than a render of it, such as\n" +
			"bitwise's own toolchain and github-workflows: render the template in --from-dir, or the\n" +
			"signed OCI artifact --ref names, with --inputs into a scratch tree, and check that <target>\n" +
			"(default .) matches it byte for byte on every rendered path. Files the template does not\n" +
			"produce are ignored. On a match, record the template in <target>'s " + template.LockPath + "\n" +
			"with adopted: true (and for --ref its channel and the signer it was verified against).\n" +
			"An adopted template is never updated; `ktiro template diff` repeats the check.\n\n" +
			"Any mismatch fails, listing the paths that differ. --dry-run checks without writing the lock.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (fromDir == "") == (refFlag == "") || inputsFile == "" {
				return errUsage(errors.New("one of --from-dir or --ref, and --inputs, are required"))
			}
			if refFlag == "" && (channel != "" || tag != "" || digest != "") {
				return errUsage(errors.New("--channel, --tag and --digest pick an artifact of --ref"))
			}
			in, err := template.ReadInputs(inputsFile)
			if err != nil {
				return err
			}
			var src template.Source = template.DirSource{Dir: fromDir}
			if refFlag != "" {
				if src, err = of.lockedSource(cmd.Context(), refFlag, channel, tag, digest); err != nil {
					return err
				}
			}
			target := targetArg(args)
			adopt, verb := template.Adopt, "adopted"
			if dryRun {
				adopt, verb = template.CheckAdoption, "would adopt"
			}
			a, err := adopt(cmd.Context(), src, in, target)
			if a != nil {
				reportAdoption(opts, a)
			}
			if err != nil {
				return err
			}
			if err := a.Err(); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(opts.ErrOut, "%s %s@%s (%s) in %s: all %d rendered paths match\n", verb, a.Entry.Name,
				a.Entry.Version, a.Entry.Digest, target, a.Files)
			return nil
		},
	}
	cmd.Flags().StringVar(&fromDir, "from-dir", "", "the template directory, holding template.yaml")
	cmd.Flags().StringVar(&refFlag, "ref", "", "the template's OCI repository, oci://<registry>/<path>[:<tag>|@<digest>]")
	pickFlags(cmd, &channel, &tag, &digest)
	cmd.Flags().StringVar(&inputsFile, "inputs", "", "the inputs document, YAML or JSON")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "check the target without writing "+template.LockPath)
	of.register(cmd)
	cmd.MarkFlagsMutuallyExclusive("from-dir", "ref")
	return cmd
}

// reportAdoption lists the rendered paths a target does not match.
func reportAdoption(opts *Options, a *template.Adoption) {
	for _, m := range a.Mismatches {
		_, _ = fmt.Fprintf(opts.Out, "differs\t%s\t%s\n", m.Path, m.Reason)
	}
}
