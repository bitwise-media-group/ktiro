// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewIntent(t *testing.T) {
	tests := []struct {
		name     string
		existing []string // intent directories already present
		extra    []string
		wantDir  string
	}{
		{"first intent", nil, nil, "0001-export-a-year-of-invoices"},
		{"next after the highest", []string{"0001-a", "0002-b"}, nil, "0003-export-a-year-of-invoices"},
		{"gaps are never filled", []string{"0001-a", "0007-b"}, nil, "0008-export-a-year-of-invoices"},
		{"slug override", []string{"0004-a"}, []string{"--slug", "zip-export"}, "0005-zip-export"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{}
			for _, d := range tt.existing {
				files["intents/"+d+"/intent.md"] = "placeholder"
			}
			dir := repoTree(t, files)
			args := append([]string{"new", "intent", "--dir", dir, "--title", "Export a year of invoices",
				"--product", "ktiro", "--author", testAuthor, "--repo", "bitwise-media-group/ktiro"}, tt.extra...)
			out, err := execute(t, args...)
			if err != nil {
				t.Fatalf("new intent: %v", err)
			}
			want := filepath.Join(dir, "intents", tt.wantDir, "intent.md")
			if strings.TrimSpace(out) != want {
				t.Errorf("output = %q, want %q", out, want)
			}
			data, err := os.ReadFile(want)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "\n# Export a year of invoices\n\n## Request\n") ||
				!strings.Contains(string(data), "  - bitwise-media-group/ktiro\n") {
				t.Errorf("intent.md =\n%s", data)
			}
		})
	}
}

// TestNewIntentPassesLint checks that a fresh stub lints clean apart from
// the empty-Request warning.
func TestNewIntentPassesLint(t *testing.T) {
	dir := t.TempDir()
	if _, err := execute(t, "new", "intent", "--dir", dir, "--title", "Stub", "--product", "ktiro",
		"--author", testAuthor); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	if got := run(context.Background(), []string{"lint", dir}, &out, &errOut); got != ExitOK {
		t.Fatalf("lint exit = %d\n%s%s", got, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "warning: ## Request is empty") {
		t.Errorf("lint output = %q, want the empty-Request warning", out.String())
	}
}

func TestNewIntentErrors(t *testing.T) {
	dir := repoTree(t, map[string]string{"intents/0001-taken/intent.md": "placeholder"})
	base := []string{"new", "intent", "--dir", dir, "--product", "ktiro", "--author", testAuthor}
	tests := []struct {
		name       string
		args       []string
		want       int
		wantStderr string
	}{
		{"missing title", base, ExitUsage, "--title, --product and --author are required"},
		{"bad author", []string{"new", "intent", "--dir", dir, "--title", "T", "--product", "ktiro", "--author", "bob"},
			ExitUsage, "author: 'bob' does not match pattern"},
		{"bad repo", append(base, "--title", "T", "--repo", "nope"), ExitUsage, "repositories[0]:"},
		{"no slug from title", append(base, "--title", "日本語"), ExitUsage, "cannot derive a slug"},
		{"extra argument", append(base, "--title", "T", "extra"), ExitUsage, "unknown command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut strings.Builder
			if got := run(context.Background(), tt.args, &out, &errOut); got != tt.want {
				t.Errorf("run(%v) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tt.wantStderr)
			}
		})
	}
}
