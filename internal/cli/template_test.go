// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

func TestTemplateStubs(t *testing.T) {
	tests := []struct {
		args      []string
		milestone string
	}{
		{[]string{"template", "update", "--channel", "stable"}, "M2"},
		{[]string{"template", "pull"}, "M2"},
		{[]string{"template", "verify"}, "M2"},
		{[]string{"template", "build"}, "M2"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			_, err := execute(t, tt.args...)
			assertNotImplemented(t, err, "ktiro template "+tt.args[1], tt.milestone)
		})
	}
}

func TestTemplateUpdateSourcesAreExclusive(t *testing.T) {
	_, err := execute(t, "template", "update", "--from-dir", ".", "--channel", "stable")
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Errorf("error = %v, want a mutually-exclusive flags error", err)
	}
}

// writeTree writes path -> content files under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// templateDir writes version of a small template, whose a.txt is given, into
// a new directory and returns it.
func templateDir(t *testing.T, version, a string) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"template.yaml": "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: app, version: " + version + "}\n" +
			"inputs: {type: object, required: [org], properties: {org: {type: string}}}\n" +
			"render: [README.md]\n",
		"files/README.md": "# {{ .Org }}\n",
		"files/a.txt":     a,
	})
	return dir
}

// rendered renders the 1.0.0 template into a new directory and returns the
// template's and the target's directories.
func rendered(t *testing.T) (base, target string) {
	t.Helper()
	base = templateDir(t, "1.0.0", "a\nb\nc\n")
	target = t.TempDir()
	inputs := filepath.Join(t.TempDir(), "inputs.json")
	writeTree(t, filepath.Dir(inputs), map[string]string{"inputs.json": `{"org": "acme"}`})
	if _, err := execute(t, "template", "render", "--from-dir", base, "--inputs", inputs, "--out", target); err != nil {
		t.Fatalf("render: %v", err)
	}
	return base, target
}

// readFile returns a file's content, or "" when it is absent.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestTemplateRender(t *testing.T) {
	_, target := rendered(t)
	if got := readFile(t, filepath.Join(target, "README.md")); got != "# acme\n" {
		t.Errorf("README.md = %q, want it rendered", got)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := lock.Entry("app"); !ok || e.Version != "1.0.0" || e.Inputs["org"] != "acme" {
		t.Errorf("lock entry = %+v, %v; want app@1.0.0 with the inputs", e, ok)
	}
}

func TestTemplateErrors(t *testing.T) {
	base, target := rendered(t)
	next := templateDir(t, "1.1.0", "a\nb\nC\n")
	badInputs := filepath.Join(t.TempDir(), "inputs.yaml")
	writeTree(t, filepath.Dir(badInputs), map[string]string{"inputs.yaml": "org: 3\n"})
	tests := []struct {
		name  string
		args  []string
		usage bool
		want  string
	}{
		{"render needs --from-dir", []string{"template", "render", "--out", target}, true, "--from-dir"},
		{"render needs --out", []string{"template", "render", "--from-dir", base}, true, "--out"},
		{"render takes no arguments", []string{"template", "render", "x"}, true, "unknown command"},
		{
			"render validates inputs",
			[]string{"template", "render", "--from-dir", base, "--inputs", badInputs, "--out", t.TempDir()},
			false, "inputs do not match",
		},
		{"diff needs --from-dir", []string{"template", "diff", target}, true, "--from-dir"},
		{"diff needs a locked target", []string{"template", "diff", "--from-dir", next, t.TempDir()}, false,
			"render it first"},
		{"update needs a source", []string{"template", "update", target}, true, "one of --from-dir or --channel"},
		{"update needs --base-dir", []string{"template", "update", "--from-dir", next, target}, true, "--base-dir"},
		{
			"update refuses a base that is not the locked one",
			[]string{"template", "update", "--from-dir", next, "--base-dir", next, target}, false,
			template.ErrBaseMismatch.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := execute(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
			if isUsage(err) != tt.usage {
				t.Errorf("isUsage(%v) = %v, want %v", err, isUsage(err), tt.usage)
			}
		})
	}
}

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

func TestTemplateUpdate(t *testing.T) {
	tests := []struct {
		name      string
		edit      string
		wantA     string
		wantOut   string
		conflicts []string
	}{
		{"clean", "mine\nb\nc\n", "mine\nb\nC\n", "modified\ta.txt\n", nil},
		{
			"conflict", "a\nb\nmine\n",
			"a\nb\n<<<<<<< current\nmine\n||||||| base app@1.0.0\nc\n=======\nC\n>>>>>>> next app@1.1.0\n",
			"conflict\ta.txt\n", []string{"a.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, target := rendered(t)
			next := templateDir(t, "1.1.0", "a\nb\nC\n")
			writeTree(t, target, map[string]string{"a.txt": tt.edit})
			out, err := execute(t, "template", "update", "--from-dir", next, "--base-dir", base, target)
			if tt.conflicts == nil && err != nil {
				t.Fatalf("update: %v", err)
			}
			if tt.conflicts != nil {
				var coded interface{ ExitCode() int }
				if !errors.Is(err, ErrConflict) || !errors.As(err, &coded) || coded.ExitCode() != ExitConflict {
					t.Fatalf("error = %v, want ErrConflict with exit code %d", err, ExitConflict)
				}
			}
			if out != tt.wantOut {
				t.Errorf("output = %q, want %q", out, tt.wantOut)
			}
			if got := readFile(t, filepath.Join(target, "a.txt")); got != tt.wantA {
				t.Errorf("a.txt = %q, want %q", got, tt.wantA)
			}
			lock, err := template.ReadLock(target)
			if err != nil {
				t.Fatal(err)
			}
			e, _ := lock.Entry("app")
			if e.Version != "1.1.0" || strings.Join(e.Conflicts, ",") != strings.Join(tt.conflicts, ",") {
				t.Errorf("lock entry = %+v, want 1.1.0 with conflicts %v", e, tt.conflicts)
			}
		})
	}
}
