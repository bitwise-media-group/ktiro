// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"flag"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// Fixtures are txtar archives (as in cmd/go's tests) rather than trees of
// .md files, so the repository's prose linters never scan records that are
// broken on purpose. In a fixture, @digest(<path>) is replaced by the
// Digest of the archive's file at <path>, so plans and gates can pin bytes
// without hand-computed hashes.

var update = flag.Bool("update", false, "rewrite golden files")

// archiveFile is one file of a txtar archive.
type archiveFile struct {
	name string
	data string
}

// readArchive parses the txtar archive at path.
func readArchive(t testing.TB, path string) []archiveFile {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return parseArchive(string(raw))
}

// parseArchive parses txtar text.
func parseArchive(raw string) []archiveFile {
	var files []archiveFile
	for _, line := range strings.SplitAfter(raw, "\n") {
		if name, ok := archiveHeader(line); ok {
			files = append(files, archiveFile{name: name})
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

// formatArchive renders files, in order, as a txtar archive.
func formatArchive(comment string, files []archiveFile) string {
	var b strings.Builder
	b.WriteString(comment)
	for _, f := range files {
		b.WriteString("-- " + f.name + " --\n" + f.data)
		if f.data != "" && !strings.HasSuffix(f.data, "\n") {
			b.WriteString("\n")
		}
	}
	return b.String()
}

var digestRef = regexp.MustCompile(`@digest\(([^)]+)\)`)

// archiveFS builds the archive's tree in memory, resolving @digest(path)
// against the referenced file with its own references resolved.
func archiveFS(t testing.TB, files []archiveFile) fstest.MapFS {
	t.Helper()
	raw := map[string]string{}
	for _, f := range files {
		raw[f.name] = f.data
	}
	resolved := map[string]string{}
	var resolve func(name string, depth int) string
	resolve = func(name string, depth int) string {
		if r, ok := resolved[name]; ok {
			return r
		}
		if depth > len(files) {
			t.Fatalf("@digest references loop at %s", name)
		}
		r := digestRef.ReplaceAllStringFunc(raw[name], func(m string) string {
			p := digestRef.FindStringSubmatch(m)[1]
			if _, ok := raw[p]; !ok {
				t.Fatalf("%s: @digest(%s): no such file in the archive", name, p)
			}
			return Digest([]byte(resolve(p, depth+1)))
		})
		resolved[name] = r
		return r
	}
	fsys := fstest.MapFS{}
	for _, f := range files {
		fsys[f.name] = &fstest.MapFile{Data: []byte(resolve(f.name, 0)), Mode: 0o644}
	}
	return fsys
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

// lintText lints fsys and formats the diagnostics as lint prints them.
func lintText(t *testing.T, fsys fstest.MapFS, opts LintOptions) string {
	t.Helper()
	ds, err := Lint(fsys, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.IsSortedFunc(ds, func(a, b Diagnostic) int { return strings.Compare(a.Path, b.Path) }) {
		t.Errorf("diagnostics are not sorted by path")
	}
	var b strings.Builder
	if err := ds.WriteText(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
