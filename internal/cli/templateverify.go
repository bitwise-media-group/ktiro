// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/oci"
)

// newTemplateVerifyCmd builds `ktiro template verify`: check a template
// artifact's sigstore bundle against ktiro's release identity.
func newTemplateVerifyCmd(opts *Options) *cobra.Command {
	var of ociFlags
	cmd := &cobra.Command{
		Use:   "verify <oci-ref>@<digest> | <oci-ref>:<tag>",
		Short: "Verify a template artifact's signature",
		Long: "Verify that the artifact has a sigstore bundle, attached through the OCI referrers API,\n" +
			"that signs its digest: keylessly by ktiro's release workflow on main with GitHub's OIDC\n" +
			"issuer (or --identity/--identity-regexp and --issuer/--issuer-regexp), or with --key.\n" +
			"Prints the verified reference with its digest, and exits non-zero if nothing verifies.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := oci.ParseReference(args[0])
			if err != nil {
				return errUsage(err)
			}
			if ref.Tag == "" && ref.Digest == "" {
				return errUsage(fmt.Errorf("%s names no artifact: add :<tag> or @<digest>", args[0]))
			}
			verifier, err := of.verifier(cmd.Context())
			if err != nil {
				return err
			}
			src := &oci.OCISource{Ref: args[0], Verifier: verifier, Client: of.client()}
			r, sig, err := src.Verify(cmd.Context())
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(opts.Out, r.Ref.String())
			_, _ = fmt.Fprintf(opts.ErrOut, "verified %s: signed by %s\n", r.Ref, describe(sig))
			return nil
		},
	}
	of.register(cmd)
	return cmd
}
