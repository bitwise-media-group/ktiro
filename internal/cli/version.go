// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/version"
)

// newVersionCmd builds `ktiro version`: the build metadata stamped into
// internal/version, the same line `ktiro --version` prints.
func newVersionCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the ktiro version, commit and build date",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(opts.Out, "%s %s\n", cmd.Root().Name(), version.String())
			return err
		},
	}
}
