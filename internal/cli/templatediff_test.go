// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateDiff(t *testing.T) {
	tests := []struct {
		name     string
		withBase bool
		want     string
	}{
		{"three-way keeps the local edit", true, "@@ -1,3 +1,3 @@\n mine\n b\n-c\n+C\n"},
		{"two-way shows the drift from next", false, "@@ -1,3 +1,3 @@\n-mine\n+a\n b\n-c\n+C\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, target := rendered(t)
			next := templateDir(t, "1.1.0", "a\nb\nC\n")
			writeTree(t, target, map[string]string{"a.txt": "mine\nb\nc\n"})
			args := []string{"template", "diff", "--from-dir", next, target}
			if tt.withBase {
				args = append(args, "--base-dir", base)
			}
			out, err := execute(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, "--- a/a.txt\n+++ b/a.txt\n") {
				t.Errorf("diff has no a.txt header:\n%s", out)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("diff =\n%s\nwant it to contain\n%s", out, tt.want)
			}
			if got := readFile(t, filepath.Join(target, "a.txt")); got != "mine\nb\nc\n" {
				t.Errorf("diff wrote to the target: a.txt = %q", got)
			}
		})
	}
}

func TestTemplateDiffInputs(t *testing.T) {
	base, target := rendered(t)
	out, err := execute(t, "template", "diff", "--from-dir", valueMetricDir(t), "--base-dir", base,
		"--inputs", writeInputs(t, "valueMetric: lead time\n"), target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "+++ b/policy.md\n") || !strings.Contains(out, "+value metric: lead time\n") {
		t.Errorf("diff =\n%s\nwant policy.md added", out)
	}
	if readFile(t, filepath.Join(target, "policy.md")) != "" {
		t.Error("diff wrote policy.md")
	}
}
