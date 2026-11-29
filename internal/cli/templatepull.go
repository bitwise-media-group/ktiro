// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
)

// newTemplatePullCmd builds `ktiro template pull`: verify a template's OCI
// artifact, then extract it.
func newTemplatePullCmd(opts *Options) *cobra.Command {
	var channel, tag, digest, out string
	var of ociFlags
	cmd := &cobra.Command{
		Use:   "pull <oci-ref> [--channel edge|stable | --tag <tag> | --digest <digest>] --out <dir>",
		Short: "Verify and extract a template's OCI artifact",
		Long: "Resolve <oci-ref> ([oci://]<registry>/<path>, optionally with :<tag> or @<digest>) to one\n" +
			"artifact, by channel (the newest edge build or stable release), tag or digest; verify its\n" +
			"signature (keyless against ktiro's release workflow by default, or --key); and only then\n" +
			"extract the template tree into --out, which must be empty or absent. The resolved\n" +
			"reference, with its digest, is printed.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return errUsage(errors.New("--out is required"))
			}
			src, err := of.source(cmd.Context(), args[0], channel, tag, digest)
			if err != nil {
				return err
			}
			r, a, err := src.Pull(cmd.Context())
			if err != nil {
				return err
			}
			n, err := oci.WriteFS(a.FS, out)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(opts.Out, r.Ref.String())
			_, _ = fmt.Fprintf(opts.ErrOut, "pulled %s, signed by %s, into %s: %d files\n", r.Ref,
				describe(src.Signature()), out, n)
			return nil
		},
	}
	pickFlags(cmd, &channel, &tag, &digest)
	cmd.Flags().StringVar(&out, "out", "", "the directory to extract into")
	of.register(cmd)
	return cmd
}
