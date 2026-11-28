// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"github.com/spf13/cobra"
)

// newLintCmd builds `ktiro lint [path]`: validate the records under path
// (default: the current directory) against the published record schemas.
//
// Stub: the records agent replaces this file in M1.
func newLintCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "lint [path]",
		Short: "Validate the ktiro records under path (default: the current directory)",
		Args:  usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M1")
		},
	}
}
