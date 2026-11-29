// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"
	"time"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// The Flux OCI artifact format `patchy build` manifests entries produce
// (patchy internal/build/fluxartifact), and the annotations it sets.
const (
	// FluxConfigMediaType is the config blob's media type; the blob is {}.
	FluxConfigMediaType = "application/vnd.cncf.flux.config.v1+json"
	// FluxContentMediaType is the one layer's media type: the tree as tar.gz.
	FluxContentMediaType = "application/vnd.cncf.flux.content.v1.tar+gzip"
	// SourceAnnotation is the repository the artifact was built from.
	SourceAnnotation = ocispec.AnnotationSource
	// RevisionAnnotation is what it was built from, e.g. main@sha1:<commit>.
	RevisionAnnotation = ocispec.AnnotationRevision
)

// Limits on what Unpack reads, so a hostile artifact cannot exhaust memory.
const (
	// MaxTreeBytes caps the unpacked size of an artifact's files.
	MaxTreeBytes = 256 << 20
	// maxEntries caps the number of tar entries.
	maxEntries = 100_000
)

// Packed is a Flux OCI artifact in memory, ready to push.
type Packed struct {
	// Manifest is the encoded image manifest.
	Manifest []byte
	// Descriptor describes Manifest; its digest is the artifact's.
	Descriptor ocispec.Descriptor
	// Config is the config blob, {}.
	Config []byte
	// Layer is the tree as a tar.gz.
	Layer []byte
}

// epoch is the fixed time every tar entry carries.
var epoch = time.Unix(0, 0).UTC()

// Pack archives fsys the way patchy's fluxartifact.Archive does (entries in
// lexical order, modes 0644 or 0755, times at the epoch, owners 0, a gzip
// header with no name or time) and wraps it as a Flux OCI artifact with the
// given manifest annotations; empty values are dropped. Packing the same
// tree twice yields the same digest.
func Pack(fsys fs.FS, annotations map[string]string) (*Packed, error) {
	layer, err := archive(fsys)
	if err != nil {
		return nil, err
	}
	config := []byte("{}")
	m := ocispec.Manifest{
		SchemaVersion: 2,
		MediaType:     ocispec.MediaTypeImageManifest,
		Config:        ocispec.Descriptor{MediaType: FluxConfigMediaType, Digest: digest.FromBytes(config), Size: 2},
		Layers: []ocispec.Descriptor{{
			MediaType: FluxContentMediaType, Digest: digest.FromBytes(layer), Size: int64(len(layer)),
		}},
	}
	for k, v := range annotations {
		if v == "" {
			continue
		}
		if m.Annotations == nil {
			m.Annotations = map[string]string{}
		}
		m.Annotations[k] = v
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return &Packed{
		Manifest: raw,
		Descriptor: ocispec.Descriptor{
			MediaType: ocispec.MediaTypeImageManifest, Digest: digest.FromBytes(raw), Size: int64(len(raw)),
		},
		Config: config,
		Layer:  layer,
	}, nil
}

// archive writes fsys as a deterministic tar.gz.
func archive(fsys fs.FS) ([]byte, error) {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	tw := tar.NewWriter(gz)
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		hdr := &tar.Header{ModTime: epoch, Format: tar.FormatPAX}
		switch {
		case d.IsDir():
			hdr.Typeflag, hdr.Name, hdr.Mode = tar.TypeDir, p+"/", 0o755
			return tw.WriteHeader(hdr)
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := fs.ReadFile(fsys, p)
			if err != nil {
				return err
			}
			hdr.Typeflag, hdr.Name, hdr.Mode, hdr.Size = tar.TypeReg, p, int64(normalMode(info.Mode())), int64(len(data))
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			_, err = tw.Write(data)
			return err
		default:
			return fmt.Errorf("%s is not a regular file or directory", p)
		}
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// normalMode keeps only the execute decision, as git and patchy do.
func normalMode(m fs.FileMode) fs.FileMode {
	if m.Perm()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// CheckManifest checks that a manifest is a Flux OCI artifact, as patchy
// packages one, and returns its content layer.
func CheckManifest(m *ocispec.Manifest) (ocispec.Descriptor, error) {
	switch {
	case m.MediaType != "" && m.MediaType != ocispec.MediaTypeImageManifest:
		return ocispec.Descriptor{}, fmt.Errorf("manifest media type is %s, not an OCI image manifest", m.MediaType)
	case m.Config.MediaType != FluxConfigMediaType:
		return ocispec.Descriptor{}, fmt.Errorf("config media type is %s, not a Flux artifact's %s",
			m.Config.MediaType, FluxConfigMediaType)
	case len(m.Layers) != 1:
		return ocispec.Descriptor{}, fmt.Errorf("a Flux artifact has one layer, this one has %d", len(m.Layers))
	case m.Layers[0].MediaType != FluxContentMediaType:
		return ocispec.Descriptor{}, fmt.Errorf("layer media type is %s, not %s", m.Layers[0].MediaType,
			FluxContentMediaType)
	case m.Layers[0].Size > MaxTreeBytes:
		return ocispec.Descriptor{}, fmt.Errorf("layer is %d bytes, over the %d byte limit", m.Layers[0].Size,
			MaxTreeBytes)
	}
	return m.Layers[0], nil
}

// Unpack reads a Flux artifact's tar.gz layer into memory. Only regular
// files and directories are accepted, every path must be relative and stay
// inside the tree, and file modes are normalised to 0644 or 0755: a
// template's output is plain files, and a link could point anywhere.
func Unpack(layer io.Reader) (fs.FS, error) {
	gz, err := gzip.NewReader(layer)
	if err != nil {
		return nil, fmt.Errorf("unpack: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	out := fstest.MapFS{}
	var total int64
	for n := 0; ; n++ {
		if n > maxEntries {
			return nil, fmt.Errorf("unpack: over %d entries", maxEntries)
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("unpack: %w", err)
		}
		name, err := entryName(hdr.Name)
		if err != nil {
			return nil, fmt.Errorf("unpack: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if name != "." {
				out[name] = &fstest.MapFile{Mode: fs.ModeDir | 0o755, ModTime: epoch}
			}
			continue
		case tar.TypeReg:
		default:
			return nil, fmt.Errorf("unpack: %s: only regular files and directories are allowed", hdr.Name)
		}
		if name == "." {
			return nil, fmt.Errorf("unpack: invalid file name %q", hdr.Name)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("unpack: %s appears twice", name)
		}
		if total += hdr.Size; hdr.Size < 0 || total > MaxTreeBytes {
			return nil, fmt.Errorf("unpack: over the %d byte limit", MaxTreeBytes)
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if err != nil {
			return nil, fmt.Errorf("unpack: %s: %w", name, err)
		}
		out[name] = &fstest.MapFile{Data: data, Mode: normalMode(fs.FileMode(hdr.Mode)), ModTime: epoch}
	}
	// A file may not also be a directory: a/b as a file and a/b/c as one.
	for name := range out {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if parent, ok := out[dir]; ok && !parent.Mode.IsDir() {
				return nil, fmt.Errorf("unpack: %s is a file and %s is inside it", dir, name)
			}
		}
	}
	return out, nil
}

// entryName cleans a tar entry's name to an fs.ValidPath, refusing absolute
// paths and any that climb out of the tree.
func entryName(name string) (string, error) {
	clean := strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
	if clean == "" {
		return ".", nil
	}
	if !fs.ValidPath(clean) || strings.Contains(clean, `\`) {
		return "", fmt.Errorf("unsafe path %q", name)
	}
	return clean, nil
}
