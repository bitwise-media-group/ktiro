// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package version

import "fmt"

// Version is injected at build time via -ldflags (see hack/build.sh). It
// defaults to dev when no release metadata is supplied.
var Version = "dev"

// Commit is injected at build time via -ldflags. It defaults to none when no
// release metadata is supplied.
var Commit = "none"

// BuildDate is injected at build time via -ldflags. It defaults to unknown
// when no release metadata is supplied.
var BuildDate = "unknown"

// String renders the build metadata in the one format every ktiro binary
// reports: "<version> (commit <commit>, built <date>)".
func String() string {
	return fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, BuildDate)
}
