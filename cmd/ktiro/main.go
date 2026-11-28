// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Command ktiro is the workstation client for ktiro: it lints and scaffolds
// the records kept in git, and renders, updates and verifies the templates
// tenants' repositories are built from.
package main

import (
	"os"

	"github.com/bitwise-media-group/ktiro/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
