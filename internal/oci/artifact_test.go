// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

func TestPackUnpack(t *testing.T) {
	tree := fstest.MapFS{
		"template.yaml":    {Data: []byte("kind: Template\n"), Mode: 0o600},
		"files/run.sh":     {Data: []byte("#!/bin/sh\n"), Mode: 0o700},
		"files/a/deep.txt": {Data: []byte("deep\n"), Mode: 0o644},
	}
	p, err := Pack(tree, map[string]string{SourceAnnotation: "https://example.com/repo", RevisionAnnotation: ""})
	if err != nil {
		t.Fatal(err)
	}
	again, err := Pack(tree, map[string]string{SourceAnnotation: "https://example.com/repo"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Descriptor.Digest != again.Descriptor.Digest {
		t.Errorf("packing twice gave %s and %s; want one deterministic digest", p.Descriptor.Digest,
			again.Descriptor.Digest)
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckManifest(&m); err != nil {
		t.Errorf("CheckManifest(Pack) = %v", err)
	}
	if _, ok := m.Annotations[RevisionAnnotation]; ok || m.Annotations[SourceAnnotation] == "" {
		t.Errorf("annotations = %v; want the source and no empty revision", m.Annotations)
	}
	got, err := Unpack(bytes.NewReader(p.Layer))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]fs.FileMode{"template.yaml": 0o644, "files/run.sh": 0o755, "files/a/deep.txt": 0o644}
	for name, mode := range want {
		info, err := fs.Stat(got, name)
		if err != nil {
			t.Fatalf("unpacked %s: %v", name, err)
		}
		if info.Mode() != mode {
			t.Errorf("%s mode = %v, want %v", name, info.Mode(), mode)
		}
		data, _ := fs.ReadFile(got, name)
		if !bytes.Equal(data, tree[name].Data) {
			t.Errorf("%s = %q, want %q", name, data, tree[name].Data)
		}
	}
}

// tarGz builds a layer from raw tar headers.
func tarGz(t *testing.T, entries ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		data := strings.Repeat("x", int(h.Size))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnpackRefuses(t *testing.T) {
	reg := func(name string) tar.Header {
		return tar.Header{Typeflag: tar.TypeReg, Name: name, Size: 1, Mode: 0o644}
	}
	tests := []struct {
		name    string
		entries []tar.Header
		want    string
	}{
		{"a parent path", []tar.Header{reg("../escape")}, "unsafe path"},
		{"an absolute path", []tar.Header{reg("/etc/passwd")}, "unsafe path"},
		{"a nested parent path", []tar.Header{reg("files/../../x")}, "unsafe path"},
		{"a symlink", []tar.Header{{Typeflag: tar.TypeSymlink, Name: "files/l", Linkname: "/etc/passwd"}},
			"only regular files"},
		{"a hard link", []tar.Header{{Typeflag: tar.TypeLink, Name: "files/l", Linkname: "template.yaml"}},
			"only regular files"},
		{"a duplicate", []tar.Header{reg("a"), reg("a")}, "appears twice"},
		{"a file used as a directory", []tar.Header{reg("a"), reg("a/b")}, "is a file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Unpack(bytes.NewReader(tarGz(t, tt.entries...)))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Unpack = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestCheckManifest(t *testing.T) {
	layer := ocispec.Descriptor{MediaType: FluxContentMediaType, Size: 1}
	config := ocispec.Descriptor{MediaType: FluxConfigMediaType}
	tests := []struct {
		name string
		m    ocispec.Manifest
		want string
	}{
		{"an image", ocispec.Manifest{Config: ocispec.Descriptor{MediaType: ocispec.MediaTypeImageConfig},
			Layers: []ocispec.Descriptor{layer}}, "config media type"},
		{"two layers", ocispec.Manifest{Config: config, Layers: []ocispec.Descriptor{layer, layer}}, "one layer"},
		{"a tar layer", ocispec.Manifest{Config: config,
			Layers: []ocispec.Descriptor{{MediaType: ocispec.MediaTypeImageLayer}}}, "layer media type"},
		{"an index", ocispec.Manifest{MediaType: ocispec.MediaTypeImageIndex}, "manifest media type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := CheckManifest(&tt.m); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("CheckManifest = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}
