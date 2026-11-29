// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"github.com/spf13/cobra"
)

// newNewCmd builds the `ktiro new` group, which scaffolds new records.
func newNewCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Scaffold a new ktiro record",
	}
	cmd.AddCommand(newNewIntentCmd(opts))
	return cmd
}
