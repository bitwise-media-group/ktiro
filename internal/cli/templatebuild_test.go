// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

func TestTemplateBuild(t *testing.T) {
	src := templateDir(t, "1.0.0", "a\n")
	out := filepath.Join(t.TempDir(), "out")
	stdout, err := execute(t, "template", "build", "--from-dir", src, "--out", out)
	if err != nil {
		t.Fatal(err)
	}
	d, err := template.TreeDigest(os.DirFS(out))
	if err != nil || stdout != d+"\n" {
		t.Errorf("stdout = %q, want the tree digest %s (%v)", stdout, d, err)
	}
	if readFile(t, filepath.Join(out, "files", "a.txt")) != "a\n" {
		t.Error("files/a.txt not built")
	}
	if _, err := execute(t, "template", "build", "--from-dir", src); err == nil || !isUsage(err) {
		t.Errorf("build without --out = %v, want a usage error", err)
	}
}
