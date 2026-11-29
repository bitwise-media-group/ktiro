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

// baselineRepo is a repository that is exactly templateDir's render for org
// acme, plus a file the template does not produce.
func baselineRepo(t *testing.T, a string) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"README.md": "# acme\n", "a.txt": a, "CHANGELOG.md": "not rendered\n"})
	return dir
}

func TestTemplateAdopt(t *testing.T) {
	tmpl := templateDir(t, "1.0.0", "a\nb\nc\n")
	target := baselineRepo(t, "a\nb\nc\n")
	inputs := writeInputs(t, "org: acme\n")

	if _, err := execute(t, "template", "adopt", "--from-dir", tmpl, "--inputs", inputs, "--dry-run", target); err != nil {
		t.Fatalf("adopt --dry-run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ".ktiro")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("adopt --dry-run wrote %s", template.LockPath)
	}
	if _, err := execute(t, "template", "adopt", "--from-dir", tmpl, "--inputs", inputs, target); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := lock.Entry("app"); !ok || !e.Adopted || e.Version != "1.0.0" || e.Inputs["org"] != "acme" {
		t.Fatalf("lock entry = %+v, want app 1.0.0 adopted", e)
	}

	// update refuses it, from a directory or a channel.
	next := templateDir(t, "1.1.0", "a\nb\nC\n")
	for _, args := range [][]string{
		{"--from-dir", next, "--base-dir", tmpl},
		{"--channel", "edge", "--ref", "oci://registry.example/templates/app", "--base-dir", tmpl},
	} {
		_, err := execute(t, append(append([]string{"template", "update"}, args...), target)...)
		if err == nil || err.Error() != "app is adopted: this repository is the template's baseline" {
			t.Errorf("update %v = %v, want it refused as adopted", args, err)
		}
	}

	// diff repeats the check: clean now, and failing once the target drifts.
	if out, err := execute(t, "template", "diff", "--from-dir", tmpl, target); err != nil || out != "" {
		t.Errorf("diff of a matching adopted target = %q, %v", out, err)
	}
	writeTree(t, target, map[string]string{"a.txt": "drifted\n"})
	out, err := execute(t, "template", "diff", "--from-dir", tmpl, target)
	if !errors.Is(err, template.ErrNotAdoptable) || out != "differs\ta.txt\tcontent differs\n" {
		t.Errorf("diff of a drifted adopted target = %q, %v; want a.txt listed and ErrNotAdoptable", out, err)
	}
}

func TestTemplateAdoptMismatch(t *testing.T) {
	tmpl := templateDir(t, "1.0.0", "a\nb\nc\n")
	target := baselineRepo(t, "a\nb\nmine\n")
	if err := os.Remove(filepath.Join(target, "README.md")); err != nil {
		t.Fatal(err)
	}
	out, err := execute(t, "template", "adopt", "--from-dir", tmpl, "--inputs", writeInputs(t, "org: acme\n"), target)
	if !errors.Is(err, template.ErrNotAdoptable) {
		t.Fatalf("adopt = %v, want ErrNotAdoptable", err)
	}
	if want := "differs\tREADME.md\tmissing\ndiffers\ta.txt\tcontent differs\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	for _, p := range []string{"README.md (missing)", "a.txt (content differs)"} {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not list %s", err, p)
		}
	}
	if _, err := os.Stat(filepath.Join(target, ".ktiro")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused adoption wrote %s", template.LockPath)
	}
}

func TestTemplateAdoptOCI(t *testing.T) {
	ref, flags, digests := ociRegistry(t)
	target := baselineRepo(t, "a\nb\nc\n")
	args := append([]string{"template", "adopt", "--ref", ref.Source(), "--channel", "stable", "--inputs",
		writeInputs(t, "org: acme\n"), target}, flags...)
	if _, err := execute(t, args...); err != nil {
		t.Fatal(err)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := lock.Entry("app")
	if !e.Adopted || e.Channel != "stable" || e.Trust == nil || e.Trust.Key != flags[2] || e.Digest != digests["v1.0.0"] {
		t.Errorf("lock entry = %+v, want adopted on stable, trusting %s", e, flags[2])
	}
}

func TestTemplateAdoptUsage(t *testing.T) {
	tmpl := templateDir(t, "1.0.0", "a\n")
	for _, args := range [][]string{
		{"--from-dir", tmpl},
		{"--inputs", writeInputs(t, "org: acme\n")},
		{"--from-dir", tmpl, "--inputs", writeInputs(t, "org: acme\n"), "--channel", "edge"},
	} {
		if _, err := execute(t, append([]string{"template", "adopt"}, args...)...); !isUsage(err) {
			t.Errorf("adopt %v = %v, want a usage error", args, err)
		}
	}
}
