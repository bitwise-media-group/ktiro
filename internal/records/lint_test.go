// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLintGolden lints each testdata/lint/<case>.txtar repository and
// compares the diagnostics with testdata/lint/<case>.golden.
func TestLintGolden(t *testing.T) {
	for _, name := range []string{
		"valid", "schema", "body", "cross", "hil", "defined", "layout", "runs", "policy", "policy-placeholder", "deployments",
		"template-lock",
	} {
		t.Run(name, func(t *testing.T) {
			base := filepath.Join("testdata", "lint", name)
			fsys := archiveFS(t, readArchive(t, base+".txtar"))
			checkGolden(t, base+".golden", lintText(t, fsys, LintOptions{}))
		})
	}
}

func TestLintValidIsClean(t *testing.T) {
	fsys := archiveFS(t, readArchive(t, filepath.Join("testdata", "lint", "valid.txtar")))
	if got := lintText(t, fsys, LintOptions{}); got != "" {
		t.Errorf("valid repository has findings:\n%s", got)
	}
}

func TestLintNoIntentsDir(t *testing.T) {
	ds, err := Lint(archiveFS(t, nil), LintOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 1 || !ds.HasErrors() || !strings.Contains(ds[0].Message, "no intents/ directory") {
		t.Errorf("Lint(empty) = %v, want one no-intents/ error", ds)
	}
}
