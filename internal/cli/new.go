// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"github.com/spf13/cobra"
)

// newNewCmd builds the `ktiro new` group, which scaffolds new records.
//
// Stub: the records agent replaces this file in M1.
func newNewCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Scaffold a new ktiro record",
	}
	cmd.AddCommand(newNewIntentCmd(opts))
	return cmd
}

// newNewIntentCmd builds `ktiro new intent`: scaffold an intent.md from the
// published intent schema.
func newNewIntentCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "intent",
		Short: "Scaffold a new intent",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.notImplemented(cmd, "M1")
		},
	}
}
