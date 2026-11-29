// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// newTemplateRenderCmd builds `ktiro template render`: render a template,
// from a directory or a verified OCI artifact, with the given inputs and
// write .ktiro/template.lock.
func newTemplateRenderCmd(opts *Options) *cobra.Command {
	var fromDir, refFlag, channel, tag, digest, inputsFile, out string
	var of ociFlags
	cmd := &cobra.Command{
		Use: "render (--from-dir <template> | --ref <oci-ref> [--channel <channel> | --tag <tag> | " +
			"--digest <digest>]) [--inputs <file>] --out <dir>",
		Short: "Render a template into a directory and record it in .ktiro/template.lock",
		Long: "Render the template in --from-dir, or the signed OCI artifact --ref names (resolved and\n" +
			"verified as `ktiro template pull` does), with the inputs in --inputs (YAML or JSON,\n" +
			"validated against the template's inputs schema) into --out, and record the template's\n" +
			"name, version, digest, source and inputs in --out's " + template.LockPath + ", and for --ref\n" +
			"the channel and the signer it was verified against, which later updates follow and hold\n" +
			"the next version to. Files already in --out that the template does not produce are left\n" +
			"alone.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if (fromDir == "") == (refFlag == "") || out == "" {
				return errUsage(errors.New("one of --from-dir or --ref, and --out, are required"))
			}
			if refFlag == "" && (channel != "" || tag != "" || digest != "") {
				return errUsage(errors.New("--channel, --tag and --digest pick an artifact of --ref"))
			}
			in := template.Inputs{}
			if inputsFile != "" {
				var err error
				if in, err = template.ReadInputs(inputsFile); err != nil {
					return err
				}
			}
			var src template.Source = template.DirSource{Dir: fromDir}
			if refFlag != "" {
				o, err := of.lockedSource(cmd.Context(), refFlag, channel, tag, digest)
				if err != nil {
					return err
				}
				src = o
			}
			r, err := template.Render(cmd.Context(), src, in)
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
	cmd.Flags().StringVar(&refFlag, "ref", "", "the template's OCI repository, oci://<registry>/<path>[:<tag>|@<digest>]")
	pickFlags(cmd, &channel, &tag, &digest)
	cmd.Flags().StringVar(&inputsFile, "inputs", "", "the inputs document, YAML or JSON")
	cmd.Flags().StringVar(&out, "out", "", "the directory to render into")
	of.register(cmd)
	cmd.MarkFlagsMutuallyExclusive("from-dir", "ref")
	return cmd
}
