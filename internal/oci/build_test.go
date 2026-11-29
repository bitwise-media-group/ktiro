// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// writeFiles writes path -> content under dir; a path's " 0755" suffix
// makes it executable.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		mode := fs.FileMode(0o644)
		if n, ok := strings.CutSuffix(name, " 0755"); ok {
			name, mode = n, 0o755
		}
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
}

// baselineRepo makes a git repository with two commits: v1.0.0 (annotated
// tag) and a later one on main, and returns its file:// URL.
func baselineRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	r, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		DefaultBranch: "refs/heads/main",
	})
	if err != nil {
		t.Fatal(err)
	}
	wt, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.com", When: time.Unix(1_800_000_000, 0)}
	commit := func(files map[string]string) {
		writeFiles(t, dir, files)
		if err := wt.AddGlob("."); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Commit("c", &git.CommitOptions{Author: sig}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("README.md", filepath.Join(dir, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	commit(map[string]string{"README.md": "bitwise-media-group toolchain v1\n", "bin/lint 0755": "#!/bin/sh\n"})
	head, err := r.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CreateTag("v1.0.0", head.Hash(), &git.CreateTagOptions{Tagger: sig, Message: "v1.0.0"}); err != nil {
		t.Fatal(err)
	}
	commit(map[string]string{"README.md": "bitwise-media-group toolchain v2\n"})
	return "file://" + dir
}

// templateSource writes a template source with the given baseline into a
// new directory.
func templateSource(t *testing.T, baseline string, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"template.yaml": "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: toolchain}\n" + baseline +
			"inputs: {type: object, additionalProperties: false, properties: {org: {type: string}}}\n",
		"files/extra.txt": "extra\n",
		"README.md":       "packaged too\n",
		"examples/a.yaml": "packaged too\n",
	}
	maps.Copy(files, extra)
	if baseline != "" {
		files["template.yaml"] += "rewrites: [{from: bitwise-media-group, to: '{{ .Org }}'}]\n"
	}
	writeFiles(t, dir, files)
	return dir
}

// localFetcher is a GitFetcher that serves one https URL from a local
// repository: template.yaml accepts only https baselines.
type localFetcher struct{ url, local string }

func (f localFetcher) Fetch(ctx context.Context, repo, ref string) (*Fetched, error) {
	if repo == f.url {
		repo = f.local
	}
	return GitFetcher{}.Fetch(ctx, repo, ref)
}

func TestBuild(t *testing.T) {
	if _, err := exec.LookPath("git-upload-pack"); err != nil {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("the file:// transport serves fixtures through git-upload-pack, and git is not installed")
		}
	}
	const url = "https://github.com/bitwise-media-group/toolchain"
	fetcher := localFetcher{url: url, local: baselineRepo(t)}
	tests := []struct {
		name, ref, readme string
	}{
		{"an annotated tag", "v1.0.0", "bitwise-media-group toolchain v1\n"},
		{"a branch", "main", "bitwise-media-group toolchain v2\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := templateSource(t, "baseline: {git: '"+url+"', ref: "+tt.ref+"}\n", nil)
			out := filepath.Join(t.TempDir(), "out")
			res, err := Build(context.Background(), src, out, fetcher)
			if err != nil {
				t.Fatal(err)
			}
			if res.Name != "toolchain" || res.Baseline == nil || res.Baseline.Ref != tt.ref || len(res.Commit) != 40 ||
				strings.Join(res.Dropped, ",") != "mise.lock" {
				t.Errorf("result = %+v", res)
			}
			got, modes := readBuilt(t, out)
			want := []string{"README.md", "baseline/README.md", "baseline/bin/lint", "examples/a.yaml", "files/extra.txt",
				"template.yaml"}
			if len(got) != len(want) {
				t.Errorf("built %v, want exactly %v", got, want)
			}
			for _, p := range want {
				if _, ok := got[p]; !ok {
					t.Errorf("built tree lacks %s", p)
				}
			}
			if got["baseline/README.md"] != tt.readme || modes["baseline/bin/lint"] != 0o755 {
				t.Errorf("baseline README = %q, lint mode = %v", got["baseline/README.md"], modes["baseline/bin/lint"])
			}
			if d, err := template.TreeDigest(os.DirFS(out)); err != nil || d != res.Digest {
				t.Errorf("TreeDigest = %s, %v; Build reported %s", d, err, res.Digest)
			}
			checkRewritten(t, out)
		})
	}
}

// checkRewritten checks that the rewrites apply at render time, not build
// time.
func checkRewritten(t *testing.T, out string) {
	t.Helper()
	r, err := template.Render(context.Background(), template.DirSource{Dir: out}, template.Inputs{"org": "acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Files {
		if f.Path == "README.md" && !strings.HasPrefix(string(f.Data), "acme toolchain") {
			t.Errorf("rendered README.md = %q", f.Data)
		}
	}
}

// readBuilt reads a built tree's files and modes by slash path.
func readBuilt(t *testing.T, out string) (map[string]string, map[string]fs.FileMode) {
	t.Helper()
	got := map[string]string{}
	modes := map[string]fs.FileMode{}
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(out, p)
		data, _ := os.ReadFile(p)
		info, _ := d.Info()
		got[filepath.ToSlash(rel)], modes[filepath.ToSlash(rel)] = string(data), info.Mode().Perm()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, modes
}

// fakeFetcher returns fixed files and records what it was asked for.
type fakeFetcher struct {
	files []template.File
	asked []string
}

func (f *fakeFetcher) Fetch(_ context.Context, repo, ref string) (*Fetched, error) {
	f.asked = append(f.asked, repo+"@"+ref)
	return &Fetched{Files: f.files}, nil
}

func TestBuildErrors(t *testing.T) {
	baseline := "baseline: {git: 'https://example.com/r', ref: v1}\n"
	tests := []struct {
		name     string
		baseline string
		extra    map[string]string
		outFiles map[string]string
		fetched  []template.File
		want     string
	}{
		{"a vendored baseline in the source", baseline, map[string]string{"baseline/x": "x\n"}, nil, nil,
			"vendored by the build"},
		{"a non-empty output", "", nil, map[string]string{"stale": "x\n"}, nil, "not empty"},
		{"an empty baseline", baseline, nil, nil, nil, "not vendored"},
		{"a baseline path that escapes", baseline, nil, nil,
			[]template.File{{Path: "../x", Mode: 0o644, Data: []byte("x")}}, "invalid path"},
		{"no manifest", "", map[string]string{"template.yaml": ""}, nil, nil, "template.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := templateSource(t, tt.baseline, tt.extra)
			out := t.TempDir()
			writeFiles(t, out, tt.outFiles)
			_, err := Build(context.Background(), src, out, &fakeFetcher{files: tt.fetched})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Build = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestBuildWithoutBaseline(t *testing.T) {
	src := templateSource(t, "", nil)
	f := &fakeFetcher{}
	res, err := Build(context.Background(), src, t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Baseline != nil || len(f.asked) != 0 {
		t.Errorf("result = %+v, fetched %v; want no baseline fetched", res, f.asked)
	}
}

func TestGitFetcherUnknownRef(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("the file:// transport needs git-upload-pack")
	}
	url := baselineRepo(t)
	if _, err := (GitFetcher{}).Fetch(context.Background(), url, "v9.9.9"); err == nil ||
		!strings.Contains(err.Error(), "v9.9.9") {
		t.Errorf("Fetch of an unknown ref = %v, want an error naming it", err)
	}
}
