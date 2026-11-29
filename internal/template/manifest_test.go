// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseManifestRender(t *testing.T) {
	tests := []struct {
		name  string
		extra string
		want  []string
	}{
		{"absent is the default", "", []string{DefaultRender}},
		{"explicit replaces the default", "render: [README.md, 'docs/**']", []string{"README.md", "docs/**"}},
		{"empty renders nothing", "render: []", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := ParseManifest([]byte(minimalManifest("t", tt.extra)))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(m.Render, tt.want) {
				t.Errorf("Render = %q, want %q", m.Render, tt.want)
			}
		})
	}
}

func TestRenderAllowlist(t *testing.T) {
	files := map[string]string{
		"files/a.txt.tmpl":       "{{ .Org }}\n",
		"files/docs/b.md.tmpl":   "{{ .Org }}\n",
		"files/README.md":        "{{ .Org }}\n",
		"files/ci.yaml":          "${{ github.sha }}\n",
		"files/deep/x/c.cfg.tmp": "verbatim {{ .Org }}\n",
	}
	inputs := "inputs: {type: object, additionalProperties: false, properties: {org: {type: string}}}"
	tests := []struct {
		name  string
		extra string
		want  map[string]string
	}{
		{
			name: "the default renders every .tmpl, at any depth",
			want: map[string]string{
				"a.txt": "acme\n", "docs/b.md": "acme\n", "README.md": "{{ .Org }}\n",
				"ci.yaml": "${{ github.sha }}\n", "deep/x/c.cfg.tmp": "verbatim {{ .Org }}\n",
			},
		},
		{
			name: "an explicit render is not merged with the default", extra: "render: [README.md]",
			want: map[string]string{
				"a.txt.tmpl": "{{ .Org }}\n", "docs/b.md.tmpl": "{{ .Org }}\n", "README.md": "acme\n",
				"ci.yaml": "${{ github.sha }}\n", "deep/x/c.cfg.tmp": "verbatim {{ .Org }}\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Render(context.Background(), mapSource(minimalManifest("t", inputs, tt.extra), files),
				Inputs{"org": "acme"})
			if err != nil {
				t.Fatal(err)
			}
			checkFiles(t, r.Files, tt.want)
		})
	}
}

// checkFiles compares rendered files with path -> content.
func checkFiles(t *testing.T, files []File, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, f := range files {
		got[f.Path] = string(f.Data)
	}
	for p, w := range want {
		if g, ok := got[p]; !ok || g != w {
			t.Errorf("%s = %q (present %v), want %q", p, g, ok, w)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("unexpected output %s", p)
		}
	}
}

func TestRenderExcludesBaselinePaths(t *testing.T) {
	manifest := minimalManifest("t",
		"baseline: {git: 'https://github.com/bitwise-media-group/github-workflows', ref: v1, "+
			"exclude: ['security/**', '**/*.secret']}")
	src := mapSource(manifest, map[string]string{
		"baseline/README.md":                     "upstream\n",
		"baseline/security/index.md":             "triage\n",
		"baseline/security/code-scanning/001.md": "triage\n",
		"baseline/docs/a.secret":                 "x\n",
		"baseline/securityx.md":                  "kept: the glob names the directory\n",
		"files/security/policy.md":               "files/ is not excluded\n",
	})
	r, err := Render(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkFiles(t, r.Files, map[string]string{
		"README.md": "upstream\n", "securityx.md": "kept: the glob names the directory\n",
		"security/policy.md": "files/ is not excluded\n",
	})
	// The digest covers the tree as vendored, excluded files included: the
	// build never vendors them, so a built tree's digest is stable.
	d, err := TreeDigest(src.FS)
	if err != nil || d != r.Entry.Digest {
		t.Errorf("TreeDigest = %s, %v; the render recorded %s", d, err, r.Entry.Digest)
	}
}

func TestBaselineExcludes(t *testing.T) {
	b := &Baseline{Exclude: []string{"security/**", "*.lock"}}
	for p, want := range map[string]bool{
		"security/a.md": true, "security/x/y.md": true, "mise.lock": true, "sub/mise.lock": false,
		"securityx": false, "README.md": false,
		".ktiro/template.lock": true, ".ktiro": true, ".ktirox/a": false,
	} {
		if got := b.Excludes(p); got != want {
			t.Errorf("Excludes(%q) = %v, want %v", p, got, want)
		}
	}
	if !(&Baseline{}).Excludes(LockPath) {
		t.Errorf("a baseline without exclude vendors %s", LockPath)
	}
	if (*Baseline)(nil).Excludes("a") {
		t.Errorf("a nil baseline excludes a path")
	}
}

func TestParseManifestErrors(t *testing.T) {
	baseline := "baseline: {git: 'https://example.com/r', ref: v1, "
	tests := []struct {
		name, extra, want string
		is                error
	}{
		{"an inputs root without additionalProperties", "inputs: {type: object, properties: {a: {}}}",
			"must be closed", errOpenInputs},
		{"an inputs root that is open", "inputs: {type: object, additionalProperties: true}", "must be closed",
			errOpenInputs},
		{"an inputs root with a schema for extras", "inputs: {type: object, additionalProperties: {type: string}}",
			"must be closed", errOpenInputs},
		{"an inputs root that is not an object", "inputs: {type: string, additionalProperties: false}",
			"must be closed", errOpenInputs},
		{"requires naming the template itself", "requires: [toolchain, t]", "names the template itself", nil},
		{"requires twice", "requires: [toolchain, toolchain]", "/requires", nil},
		{"requires a non-DNS label", "requires: [Toolchain]", "/requires/0", nil},
		{"requires an empty name", "requires: ['']", "/requires/0", nil},
		{"an invalid exclude glob", baseline + "exclude: ['[']}", "baseline.exclude: invalid glob", nil},
		{"an empty exclude glob", baseline + "exclude: ['']}", "/baseline/exclude/0", nil},
		{"exclude twice", baseline + "exclude: [a, a]}", "/baseline/exclude", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseManifest([]byte(minimalManifest("t", tt.extra)))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseManifest() = %v, want an error containing %q", err, tt.want)
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("ParseManifest() = %v, want errors.Is %v", err, tt.is)
			}
		})
	}
}

func TestManifestRequires(t *testing.T) {
	m, err := ParseManifest([]byte(minimalManifest("intents", "requires: [toolchain, workflows-github-actions]")))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Requires, []string{"toolchain", "workflows-github-actions"}) {
		t.Errorf("Requires = %q", m.Requires)
	}
	// Not enforced at render time: one repository cannot see the others.
	if _, err := Render(context.Background(), mapSource(minimalManifest("intents",
		"requires: [toolchain]"), map[string]string{"files/a": "a"}), nil); err != nil {
		t.Errorf("Render of a template with requires = %v, want it rendered", err)
	}
}

func TestNoInputsSchemaTakesNoInputs(t *testing.T) {
	src := mapSource(minimalManifest("t"), map[string]string{"files/a": "a"})
	if _, err := Render(context.Background(), src, Inputs{}); err != nil {
		t.Errorf("Render with no inputs = %v", err)
	}
	if _, err := Render(context.Background(), src, Inputs{"org": "acme"}); !errors.Is(err, ErrInvalidInputs) {
		t.Errorf("Render with an input the template does not take = %v, want ErrInvalidInputs", err)
	}
}

// TestTemplatesDefaultRender checks that dropping the explicit
// render: ["**/*.tmpl"] from the templates/ manifests left their renders
// byte for byte as they were: the default is the same allowlist. The
// manifests' digests change, as template.yaml is part of the digest; the
// output does not. A baseline template gets a stand-in baseline/, which the
// allowlist never applies to.
func TestTemplatesDefaultRender(t *testing.T) {
	for _, name := range []string{"agents", "intents", "toolchain", "workflows-github-actions"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("..", "..", "templates", name)
			manifest, err := os.ReadFile(filepath.Join(dir, ManifestFile))
			if err != nil {
				t.Fatal(err)
			}
			if m, err := ParseManifest(manifest); err != nil || !slices.Equal(m.Render, []string{DefaultRender}) {
				t.Fatalf("templates/%s: Render = %v, %v; want the default, with no explicit render", name, m, err)
			}
			in, err := ReadInputs(filepath.Join(dir, "examples", "bitwise-media-group.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			implicit := dirTree(t, dir)
			implicit[BaselineDir+"/README.md"] = &fstest.MapFile{Data: []byte("bitwise-media-group\n"), Mode: 0o644}
			explicit := fstest.MapFS{}
			maps.Copy(explicit, implicit)
			explicit[ManifestFile] = &fstest.MapFile{Data: append(bytes.Clone(manifest), "render: [\"**/*.tmpl\"]\n"...)}
			if bytes.Contains(manifest, []byte("\nbaseline:")) {
				// Every baseline template here has no files/ of its own.
				if _, err := os.Stat(filepath.Join(dir, FilesDir)); err == nil {
					t.Fatalf("templates/%s has a baseline and files/", name)
				}
			} else {
				delete(implicit, BaselineDir+"/README.md")
				delete(explicit, BaselineDir+"/README.md")
			}
			a, err := Render(context.Background(), FSSource{FS: implicit}, in)
			if err != nil {
				t.Fatal(err)
			}
			b, err := Render(context.Background(), FSSource{FS: explicit}, in)
			if err != nil {
				t.Fatal(err)
			}
			if len(a.Files) != len(b.Files) {
				t.Fatalf("renders have %d and %d files", len(a.Files), len(b.Files))
			}
			for i := range a.Files {
				if !sameFile(&a.Files[i], &b.Files[i]) || a.Files[i].Path != b.Files[i].Path {
					t.Errorf("%s differs between the default and the explicit render", a.Files[i].Path)
				}
			}
			if a.Entry.Digest == b.Entry.Digest {
				t.Errorf("digests match although template.yaml differs")
			}
		})
	}
}

// dirTree reads a template directory's template.yaml and files/ into a
// MapFS.
func dirTree(t *testing.T, dir string) fstest.MapFS {
	t.Helper()
	fsys := fstest.MapFS{}
	data, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	fsys[ManifestFile] = &fstest.MapFile{Data: data}
	files, err := readTree(os.DirFS(dir), FilesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		fsys[FilesDir+"/"+f.Path] = &fstest.MapFile{Data: f.Data, Mode: f.Mode}
	}
	return fsys
}
