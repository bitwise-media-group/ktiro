// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// logoPNG is a binary baseline file: it contains NUL bytes and the string a
// rewrite targets, which must survive untouched.
var logoPNG = []byte("PNG\x00\x01\x02bitwise-media-group\x00\xff\n")

// renderFixture extracts testdata/render.txtar, adds the binary, changes
// into the directory and returns the inputs, so the lock records the
// stable source dir:template.
func renderFixture(t *testing.T) Inputs {
	t.Helper()
	dir := extractArchive(t, filepath.Join("testdata", "render.txtar"))
	if err := os.WriteFile(filepath.Join(dir, "template", "baseline", "logo.png"), logoPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	in, err := ReadInputs("inputs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestRenderGolden(t *testing.T) {
	golden, err := filepath.Abs(filepath.Join("testdata", "render.golden.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	in := renderFixture(t)
	r, err := Render(context.Background(), DirSource{Dir: "template"}, in)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if err := r.Write("out"); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	logo, err := os.ReadFile(filepath.Join("out", "logo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(logo, logoPNG) {
		t.Errorf("binary logo.png = %q, want it byte for byte (no rewrites): %q", logo, logoPNG)
	}
	var files []archiveFile
	for _, f := range readDirFiles(t, "out") {
		if f.name != "logo.png" {
			files = append(files, f)
		}
	}
	checkGolden(t, golden, formatArchive(
		"The rendered testdata/render.txtar, lock included, less the binary logo.png.\n", files))
}

func TestRenderIsDeterministic(t *testing.T) {
	in := renderFixture(t)
	ctx := context.Background()
	first, err := Render(ctx, DirSource{Dir: "template"}, in)
	if err != nil {
		t.Fatal(err)
	}
	// Same inputs, keys in another order, read from JSON.
	reordered, err := ParseInputs([]byte(`{"products":["web","api"],"forge":"github","tenant":{"org":"acme"}}`))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Render(ctx, DirSource{Dir: "template"}, reordered)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Files) != len(second.Files) {
		t.Fatalf("renders produced %d and %d files", len(first.Files), len(second.Files))
	}
	for i := range first.Files {
		if !sameFile(&first.Files[i], &second.Files[i]) || first.Files[i].Path != second.Files[i].Path {
			t.Errorf("file %d differs: %s vs %s", i, first.Files[i].Path, second.Files[i].Path)
		}
	}
	if first.Entry.InputsHash != second.Entry.InputsHash || first.Entry.Digest != second.Entry.Digest {
		t.Errorf("entries differ: %+v vs %+v", first.Entry, second.Entry)
	}
	a, _ := (&Lock{Templates: []LockEntry{first.Entry}}).Marshal()
	b, _ := (&Lock{Templates: []LockEntry{second.Entry}}).Marshal()
	if !bytes.Equal(a, b) {
		t.Errorf("locks differ:\n%s\n%s", a, b)
	}

	digest, err := TreeDigest(os.DirFS("template"))
	if err != nil || digest != first.Entry.Digest {
		t.Errorf("TreeDigest() = %q, %v; want the render's digest %q", digest, err, first.Entry.Digest)
	}
	// Files beside the tree do not change the digest; a mode change does.
	writeTestFile(t, "template", "CHANGELOG.md", "# Changelog\n", 0o644)
	if d, _ := TreeDigest(os.DirFS("template")); d != digest {
		t.Errorf("digest changed with a file outside template.yaml, files/ and baseline/")
	}
	if err := os.Chmod(filepath.Join("template", "files", "README.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if d, _ := TreeDigest(os.DirFS("template")); d == digest {
		t.Errorf("digest did not change with a file's mode")
	}
}

func TestRenderFuncs(t *testing.T) {
	src := mapSource(minimalManifest("funcs", "render: [out.txt]",
		"inputs: {type: object, additionalProperties: false, properties: {obj: {type: object}}}"), map[string]string{
		"files/out.txt": `{{ "  x  " | trim }}|{{ "a-b" | replace "-" "_" }}|{{ "prefix-x" | trimPrefix "prefix-" }}|` +
			`{{ "x.yaml" | trimSuffix ".yaml" }}|{{ contains "b" "abc" }}|{{ hasPrefix "a" "abc" }}|` +
			`{{ hasSuffix "c" "abc" }}|{{ split "," "a,b" | join "+" }}|{{ toJson .Obj }}|` +
			`{{ hasKey .Obj "K" }}|{{ "" | default "d" }}|{{ "a\nb" | indent 2 }}|{{ lower "AB" }}`,
	})
	r, err := Render(context.Background(), src, Inputs{"obj": map[string]any{"k": "<v>", "n": int64(1)}})
	if err != nil {
		t.Fatal(err)
	}
	// Templates see keys capitalised, toJson included.
	const want = `x|a_b|x|x|true|true|true|a+b|{"K":"<v>","N":1}|true|d|  a` + "\n" + `  b|ab`
	if got := string(r.Files[0].Data); got != want {
		t.Errorf("rendered %q, want %q", got, want)
	}
}

func TestRenderErrors(t *testing.T) {
	inputsSchema := "inputs:\n  type: object\n  additionalProperties: false\n  required: [tenant]\n  properties:\n" +
		"    tenant:\n      type: object\n      required: [org]\n      properties:\n" +
		"        org: { type: string, pattern: '^[a-z]+$' }"
	tests := []struct {
		name     string
		manifest string
		files    map[string]string
		fsys     fstest.MapFS // instead of manifest and files
		inputs   Inputs
		want     string
		wantIs   error
	}{
		{
			name: "missing required input", manifest: minimalManifest("t", inputsSchema),
			files: map[string]string{"files/a": "a"}, inputs: Inputs{},
			want: "missing property 'tenant'", wantIs: ErrInvalidInputs,
		},
		{
			name: "input fails pattern", manifest: minimalManifest("t", inputsSchema),
			files:  map[string]string{"files/a": "a"},
			inputs: Inputs{"tenant": map[string]any{"org": "Not Valid"}},
			want:   "/tenant/org", wantIs: ErrInvalidInputs,
		},
		{
			name: "missing key in template", manifest: minimalManifest("t", "render: [a]"),
			files: map[string]string{"files/a": "{{ .Nope }}"}, inputs: Inputs{},
			want: `map has no entry for key "Nope"`,
		},
		{
			name: "template parse error", manifest: minimalManifest("t", "render: [a]"),
			files: map[string]string{"files/a": "{{ .X "}, want: "parse files/a",
		},
		{
			name: "no file or env access", manifest: minimalManifest("t", "render: [a]"),
			files: map[string]string{"files/a": `{{ env "HOME" }}`}, want: `function "env" not defined`,
		},
		{
			name: "baseline not vendored",
			manifest: minimalManifest("t",
				"baseline: {git: 'https://github.com/bitwise-media-group/toolchain', ref: v4.2.0}"),
			files: map[string]string{"files/a": "a"}, want: "is not vendored in baseline/",
		},
		{
			name: "baseline undeclared", manifest: minimalManifest("t"),
			files: map[string]string{"baseline/a": "a"}, want: "declares no baseline",
		},
		{name: "renders nothing", manifest: minimalManifest("t"), want: "renders nothing"},
		{
			name: "two files render to one path", manifest: minimalManifest("t", "render: ['*.tmpl']"),
			files: map[string]string{"files/a": "x", "files/a.tmpl": "y"}, want: "both render to a",
		},
		{
			name: "invalid glob", manifest: minimalManifest("t", "render: ['[']"),
			files: map[string]string{"files/a": "a"}, want: "invalid glob",
		},
		{
			name: "rewrites need a baseline", manifest: minimalManifest("t", "rewrites: [{from: a, to: b}]"),
			files: map[string]string{"files/a": "a"}, want: "baseline",
		},
		{
			name: "unknown manifest field", manifest: minimalManifest("t", "bogus: true"),
			files: map[string]string{"files/a": "a"}, want: "additional properties 'bogus'",
		},
		{
			name: "wrong kind", manifest: strings.Replace(minimalManifest("t"), "kind: Template", "kind: Nope", 1),
			files: map[string]string{"files/a": "a"}, want: "/kind",
		},
		{
			name: "remote schema reference", manifest: minimalManifest("t",
				"inputs: {type: object, additionalProperties: false, $ref: 'https://example.com/schema.json'}"),
			files: map[string]string{"files/a": "a"}, want: "only local references",
		},
		{
			name: "output inside .git", manifest: minimalManifest("t"),
			files: map[string]string{"files/.git/config": "a"}, want: "inside .git",
		},
		{
			name: "output over the lock", manifest: minimalManifest("t"),
			files: map[string]string{"files/.ktiro/template.lock": "a"}, want: "reserved for the lock",
		},
		{
			name: "keys collide once capitalised", manifest: minimalManifest("t",
				"inputs: {type: object, additionalProperties: false, properties: {org: {}, Org: {}}}"),
			files: map[string]string{"files/a": "a"}, inputs: Inputs{"org": "a", "Org": "b"},
			want: "both read as .Org",
		},
		{
			name: "symlink", fsys: fstest.MapFS{
				ManifestFile: {Data: []byte(minimalManifest("t"))},
				"files/link": {Data: []byte("a"), Mode: fs.ModeSymlink},
			},
			want: "only regular files",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := mapSource(tt.manifest, tt.files)
			if tt.fsys != nil {
				src = FSSource{FS: tt.fsys}
			}
			_, err := Render(context.Background(), src, tt.inputs)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Render() error = %v, want it to contain %q", err, tt.want)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("Render() error = %v, want errors.Is %v", err, tt.wantIs)
			}
		})
	}
}

func TestParseInputs(t *testing.T) {
	tests := []struct {
		name, in, wantJSON, wantErr string
	}{
		{name: "yaml", in: "tenant:\n  org: acme\nn: 3\nf: 1.5\n", wantJSON: `{"f":1.5,"n":3,"tenant":{"org":"acme"}}`},
		{name: "json", in: `{"tenant":{"org":"acme"},"n":3,"f":1.5}`, wantJSON: `{"f":1.5,"n":3,"tenant":{"org":"acme"}}`},
		{name: "empty", in: "", wantJSON: `{}`},
		{name: "timestamp reads as a string", in: "since: 2026-01-02\n", wantJSON: `{"since":"2026-01-02T00:00:00Z"}`},
		{name: "not an object", in: "- a\n", wantErr: "want an object"},
		{name: "two documents", in: "a: 1\n---\nb: 2\n", wantErr: "single YAML document"},
		{name: "non-string key", in: "1: a\n", wantErr: "is not a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := ParseInputs([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseInputs() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := in.canonical()
			if err != nil || string(got) != tt.wantJSON {
				t.Errorf("canonical = %s, %v; want %s", got, err, tt.wantJSON)
			}
		})
	}
}

func TestInputsHash(t *testing.T) {
	tests := []struct {
		name string
		in   Inputs
		want string
	}{
		// sha256 of "{}".
		{"empty", Inputs{}, "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		{"nil is empty", nil, "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		// sha256 of `{"a":"<&>","b":1}`: no HTML escaping, sorted keys.
		{"canonical", Inputs{"b": 1, "a": "<&>"}, "sha256:2518c613e194f0b8e3ed57ff4cca4b4b2165a5e45fa05c7f27cbb2fa76d5bc8c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Hash()
			if err != nil || got != tt.want {
				t.Errorf("Hash() = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}
