// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// TestBuildExcludes checks that baseline.exclude keeps a baseline's files
// out of the built tree, so out of the packed artifact and every render,
// and that the build stays deterministic.
func TestBuildExcludes(t *testing.T) {
	baseline := "baseline: {git: 'https://example.com/r', ref: v1, exclude: ['security/**']}\n"
	fetcher := &fakeFetcher{files: []template.File{
		{Path: "README.md", Mode: 0o644, Data: []byte("bitwise-media-group\n")},
		{Path: "security/index.md", Mode: 0o644, Data: []byte("triage\n")},
		{Path: "security/code-scanning/001.md", Mode: 0o644, Data: []byte("triage\n")},
		{Path: "securityx.md", Mode: 0o644, Data: []byte("kept\n")},
	}}
	build := func() (*BuildResult, string) {
		t.Helper()
		out := filepath.Join(t.TempDir(), "out")
		res, err := Build(context.Background(), templateSource(t, baseline, nil), out, fetcher)
		if err != nil {
			t.Fatal(err)
		}
		return res, out
	}
	res, out := build()
	if want := []string{"security/code-scanning/001.md", "security/index.md"}; !slices.Equal(res.Excluded, want) ||
		len(res.Dropped) != 0 {
		t.Errorf("Excluded = %v, Dropped = %v; want %v and none dropped", res.Excluded, res.Dropped, want)
	}
	got, _ := readBuilt(t, out)
	for _, p := range []string{"baseline/security/index.md", "baseline/security/code-scanning/001.md"} {
		if _, ok := got[p]; ok {
			t.Errorf("built tree has excluded %s", p)
		}
	}
	for _, p := range []string{"baseline/README.md", "baseline/securityx.md"} {
		if _, ok := got[p]; !ok {
			t.Errorf("built tree lacks %s", p)
		}
	}

	packed, err := Pack(os.DirFS(out), nil)
	if err != nil {
		t.Fatal(err)
	}
	unpacked, err := Unpack(bytes.NewReader(packed.Layer))
	if err != nil {
		t.Fatal(err)
	}
	_ = fs.WalkDir(unpacked, ".", func(p string, _ fs.DirEntry, err error) error {
		if err == nil && (p == "baseline/security" || filepath.Dir(p) == "baseline/security") {
			t.Errorf("the packed artifact has %s", p)
		}
		return err
	})
	r, err := template.Render(context.Background(), template.FSSource{FS: unpacked}, template.Inputs{"org": "acme"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Files {
		if f.Path == "security/index.md" || f.Path == "security/code-scanning/001.md" {
			t.Errorf("the render has excluded %s", f.Path)
		}
	}

	// Building again gives the same tree digest and the same artifact.
	again, againOut := build()
	if again.Digest != res.Digest {
		t.Errorf("tree digests %s and %s differ", res.Digest, again.Digest)
	}
	repacked, err := Pack(os.DirFS(againOut), nil)
	if err != nil {
		t.Fatal(err)
	}
	if repacked.Descriptor.Digest != packed.Descriptor.Digest {
		t.Errorf("artifact digests %s and %s differ", packed.Descriptor.Digest, repacked.Descriptor.Digest)
	}
}

// TestBuildExcludesDropped checks that an excluded symlink or gitlink is
// reported as excluded, not dropped.
func TestBuildExcludesDropped(t *testing.T) {
	baseline := "baseline: {git: 'https://example.com/r', ref: v1, exclude: ['security/**']}\n"
	f := droppingFetcher{files: []template.File{{Path: "README.md", Mode: 0o644, Data: []byte("x\n")}},
		dropped: []string{"CLAUDE.md", "security/link"}}
	res, err := Build(context.Background(), templateSource(t, baseline, nil), filepath.Join(t.TempDir(), "out"), f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Dropped, []string{"CLAUDE.md"}) || !slices.Equal(res.Excluded, []string{"security/link"}) {
		t.Errorf("Dropped = %v, Excluded = %v", res.Dropped, res.Excluded)
	}
}

// droppingFetcher returns fixed files and dropped paths.
type droppingFetcher struct {
	files   []template.File
	dropped []string
}

func (f droppingFetcher) Fetch(context.Context, string, string) (*Fetched, error) {
	return &Fetched{Files: f.files, Dropped: f.dropped}, nil
}
