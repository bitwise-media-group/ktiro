// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// Fixtures are txtar archives (as in cmd/go's tests) rather than trees on
// disk, so the repository's prose, license and shell linters never touch the
// templates' unrendered {{ … }} files. A header's optional trailing 0755 is
// the file's mode.

var update = flag.Bool("update", false, "rewrite golden files")

// archiveFile is one file of a txtar archive.
type archiveFile struct {
	name string
	mode fs.FileMode
	data string
}

// readArchive parses the txtar archive at path.
func readArchive(t *testing.T, path string) []archiveFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var files []archiveFile
	for _, line := range strings.SplitAfter(string(raw), "\n") {
		if name, ok := archiveHeader(line); ok {
			f := archiveFile{name: name, mode: 0o644}
			if n, ok := strings.CutSuffix(name, " 0755"); ok {
				f.name, f.mode = n, 0o755
			}
			files = append(files, f)
			continue
		}
		if len(files) > 0 {
			files[len(files)-1].data += line
		}
	}
	return files
}

// archiveHeader parses a "-- name --" line.
func archiveHeader(line string) (string, bool) {
	line = strings.TrimSuffix(line, "\n")
	if !strings.HasPrefix(line, "-- ") || !strings.HasSuffix(line, " --") || len(line) < 7 {
		return "", false
	}
	return line[3 : len(line)-3], true
}

// formatArchive renders files, sorted, as a txtar archive.
func formatArchive(comment string, files []archiveFile) string {
	slices.SortFunc(files, func(a, b archiveFile) int { return strings.Compare(a.name, b.name) })
	var b strings.Builder
	b.WriteString(comment)
	for _, f := range files {
		b.WriteString("-- " + f.name)
		if f.mode == 0o755 {
			b.WriteString(" 0755")
		}
		b.WriteString(" --\n" + f.data)
		if f.data != "" && !strings.HasSuffix(f.data, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

// extractArchive writes the archive at path into a new temporary directory
// and returns it.
func extractArchive(t *testing.T, path string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range readArchive(t, path) {
		writeTestFile(t, dir, f.name, f.data, f.mode)
	}
	return dir
}

// writeTestFile writes one file under dir, creating its parents, with an
// exact mode.
func writeTestFile(t *testing.T, dir, name, data string, mode fs.FileMode) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

// readDirFiles reads every regular file under dir as archive files.
func readDirFiles(t *testing.T, dir string) []archiveFile {
	t.Helper()
	var files []archiveFile
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, archiveFile{name: filepath.ToSlash(rel), mode: gitMode(info.Mode()), data: string(data)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// checkGolden compares got with the golden file, or rewrites it under
// -update.
func checkGolden(t *testing.T, golden, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs (run go test -update to accept):\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
	}
}

// minimalManifest is the smallest valid template.yaml, plus extra lines.
func minimalManifest(name string, extra ...string) string {
	return "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\nmetadata:\n  name: " + name + "\n" +
		strings.Join(extra, "\n") + "\n"
}

// mapSource builds an in-memory template from path -> content, with
// template.yaml given separately. A path's trailing " 0755" is its mode.
func mapSource(manifest string, files map[string]string) FSSource {
	fsys := fstest.MapFS{ManifestFile: {Data: []byte(manifest), Mode: 0o644}}
	for p, data := range files {
		mode := fs.FileMode(0o644)
		if n, ok := strings.CutSuffix(p, " 0755"); ok {
			p, mode = n, 0o755
		}
		fsys[p] = &fstest.MapFile{Data: []byte(data), Mode: mode}
	}
	return FSSource{FS: fsys, Origin: Origin{Source: "test:" + manifestName(manifest)}}
}

// manifestName pulls metadata.name out of a manifest built by
// minimalManifest, for a readable Source.
func manifestName(manifest string) string {
	_, rest, _ := strings.Cut(manifest, "name: ")
	name, _, _ := strings.Cut(rest, "\n")
	return name
}
