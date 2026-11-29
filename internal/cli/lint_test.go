// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testAuthor = "sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ"
	// goodIntent is a minimal valid intent.md for intents/0001-good.
	goodIntent = "---\napiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Intent\nid: \"0001\"\nslug: good\n" +
		"title: Good\nproduct: ktiro\nauthor: " + testAuthor + "\n---\n\n# Good\n\n## Request\n\nText.\n"
)

// repoTree writes path -> content into a new temporary directory, with
// template_test.go's writeTree, and returns the directory.
// goodPolicy is a minimal valid policy.md: a real intents repository always has one, and without it lint warns.
const goodPolicy = "---\napiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Policy\ntenant: test\n" +
	"valueMetric: { name: Hours, unit: h, definition: Hours saved., source: Estimated. }\n" +
	"wip: { defining: 1, planning: 1, engineering: 1, technical: 1, business: 1, operate: 1 }\n" +
	"mergeLane: 1\nbugReserve: 0\ngates:\n" +
	"  intent-accepted: { skip: [] }\n  plan-approved: { skip: [] }\n  ready-for-review: { skip: [] }\n" +
	"  technically-sound: { skip: [] }\n  results-accepted: { skip: [] }\n  outcome-confirmed: { skip: [] }\n" +
	"alwaysPerson: []\ninterruptions: { reassignAfter: PT24H }\n---\n\n# Policy\n\nNo skips.\n"

// repoTree writes files into a fresh intents repository, adding goodPolicy as policy.md unless files names one.
func repoTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, ok := files["policy.md"]; !ok {
		files["policy.md"] = goodPolicy
	}
	writeTree(t, dir, files)
	return dir
}

func TestLintExitCodes(t *testing.T) {
	clean := repoTree(t, map[string]string{"intents/0001-good/intent.md": goodIntent})
	warnings := repoTree(t, map[string]string{
		"intents/0001-good/intent.md": goodIntent,
		"intents/0001-good/notes.txt": "unknown",
	})
	broken := repoTree(t, map[string]string{
		"intents/0001-good/intent.md": strings.Replace(goodIntent, "# Good", "# Bad", 1),
	})
	empty := t.TempDir()
	tests := []struct {
		name       string
		args       []string
		want       int
		wantStdout string
		wantStderr string
	}{
		{"clean", []string{"lint", clean}, ExitOK, "", "lint: no errors, 0 warnings"},
		{"warnings only", []string{"lint", warnings}, ExitOK, "notes.txt: warning: unknown file", "1 warning"},
		{"errors", []string{"lint", broken}, ExitError, "intent.md:11: error: the H1 must equal the title",
			"error: lint found errors: 1 error, 0 warnings"},
		{"not an intents repository", []string{"lint", empty}, ExitError, "error: no intents/ directory", ""},
		{"missing path", []string{"lint", filepath.Join(empty, "nope")}, ExitError, "", "no such file"},
		{"bad format", []string{"lint", "--format", "yaml", clean}, ExitUsage, "", "--format must be text or json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut strings.Builder
			if got := run(context.Background(), tt.args, &out, &errOut); got != tt.want {
				t.Errorf("run(%v) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
			}
			if !strings.Contains(out.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", out.String(), tt.wantStdout)
			}
			if !strings.Contains(errOut.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tt.wantStderr)
			}
		})
	}
}

func TestLintPaths(t *testing.T) {
	dir := repoTree(t, map[string]string{"intents/0001-good/notes.txt": "", "intents/0001-good/intent.md": goodIntent})
	out, err := execute(t, "lint", dir)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.ToSlash(filepath.Join(dir, "intents/0001-good/notes.txt")) + ": warning: unknown file"
	if !strings.HasPrefix(out, want) {
		t.Errorf("output = %q, want it to start with %q", out, want)
	}
}

func TestLintJSON(t *testing.T) {
	dir := repoTree(t, map[string]string{
		"intents/0001-good/intent.md": strings.Replace(goodIntent, "# Good", "# Bad", 1),
		"intents/0001-good/notes.txt": "",
	})
	out, err := execute(t, "lint", "--format", "json", dir)
	if !errors.Is(err, ErrLintFailed) {
		t.Fatalf("error = %v, want ErrLintFailed", err)
	}
	var report struct {
		Errors      int `json:"errors"`
		Warnings    int `json:"warnings"`
		Diagnostics []struct {
			Path     string `json:"path"`
			Line     int    `json:"line"`
			Severity string `json:"severity"`
			Message  string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if report.Errors != 1 || report.Warnings != 1 || len(report.Diagnostics) != 2 {
		t.Fatalf("report = %+v", report)
	}
	if d := report.Diagnostics[0]; d.Line != 11 || d.Severity != "error" || !strings.HasSuffix(d.Path, "intent.md") {
		t.Errorf("first diagnostic = %+v", d)
	}
}
