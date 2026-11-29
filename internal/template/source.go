// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// DevVersion is the version locked for a template that states none: a
// directory source whose manifest has no metadata.version. As a semver
// pre-release of 0.0.0 it sorts before every release.
const DevVersion = "0.0.0-dev"

// Origin identifies a fetched template: where it came from and what it is.
type Origin struct {
	// Source is recorded in the lock: dir:<path> for a directory,
	// oci://<registry>/templates/<name> for an artifact.
	Source string
	// Version is the release version. Empty falls back to the manifest's
	// metadata.version, then [DevVersion].
	Version string
	// Digest is "sha256:<hex>". Empty means the tree digest ([TreeDigest])
	// of the fetched files; an OCI source sets the artifact's digest.
	Digest string
	// Channel is the release channel an OCI source was resolved through,
	// recorded in the lock; empty otherwise.
	Channel string
	// Trust is the signer an OCI source was verified against, recorded in
	// the lock; nil otherwise.
	Trust *Trust
}

// Source supplies a template's tree, rooted at the directory holding
// template.yaml. [DirSource] reads a local directory; the OCI client (M2)
// pulls, verifies and hands over a published artifact.
type Source interface {
	// Fetch returns the template's files and identity.
	Fetch(ctx context.Context) (fs.FS, Origin, error)
}

// DirSource is a template in a local directory, e.g. templates/intents.
type DirSource struct {
	// Dir is the template's directory.
	Dir string
}

// Fetch implements [Source]. The lock records the path as given, so a
// committed lock does not carry the machine's absolute paths.
func (s DirSource) Fetch(context.Context) (fs.FS, Origin, error) {
	info, err := os.Stat(s.Dir)
	if err != nil {
		return nil, Origin{}, fmt.Errorf("template source: %w", err)
	}
	if !info.IsDir() {
		return nil, Origin{}, fmt.Errorf("template source %s: not a directory", s.Dir)
	}
	return os.DirFS(s.Dir), Origin{Source: "dir:" + filepath.ToSlash(filepath.Clean(s.Dir))}, nil
}

// FSSource is a template already in hand as an fs.FS, such as an unpacked
// artifact or a test fixture.
type FSSource struct {
	// FS is the template tree.
	FS fs.FS
	// Origin identifies it; empty Version and Digest are derived as usual.
	Origin Origin
}

// Fetch implements [Source].
func (s FSSource) Fetch(context.Context) (fs.FS, Origin, error) {
	if s.FS == nil {
		return nil, Origin{}, errors.New("template source: no file system")
	}
	return s.FS, s.Origin, nil
}

// Template is a fetched template with its manifest parsed and its identity
// resolved.
type Template struct {
	// Manifest is the parsed template.yaml.
	Manifest *Manifest
	// Origin has Version and Digest filled in.
	Origin Origin

	files    []File // files/, relative to it
	baseline []File // baseline/, relative to it
}

// Load fetches src, parses its manifest and reads its tree.
func Load(ctx context.Context, src Source) (*Template, error) {
	fsys, origin, err := src.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	data, err := fs.ReadFile(fsys, ManifestFile)
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", origin.Source, err)
	}
	m, err := ParseManifest(data)
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", origin.Source, err)
	}
	t := &Template{Manifest: m, Origin: origin}
	if t.files, err = readTree(fsys, FilesDir); err != nil {
		return nil, fmt.Errorf("template %s: %w", origin.Source, err)
	}
	if t.baseline, err = readTree(fsys, BaselineDir); err != nil {
		return nil, fmt.Errorf("template %s: %w", origin.Source, err)
	}
	switch {
	case m.Baseline != nil && t.baseline == nil:
		return nil, fmt.Errorf("template %s: baseline %s@%s is not vendored in %s/ (ktiro template build fetches it)",
			origin.Source, m.Baseline.Git, m.Baseline.Ref, BaselineDir)
	case m.Baseline == nil && t.baseline != nil:
		return nil, fmt.Errorf("template %s: %s/ is present but template.yaml declares no baseline",
			origin.Source, BaselineDir)
	case t.files == nil && t.baseline == nil:
		return nil, fmt.Errorf("template %s: no %s/ and no %s/: the template renders nothing",
			origin.Source, FilesDir, BaselineDir)
	}
	if t.Origin.Version == "" {
		t.Origin.Version = cmp.Or(m.Metadata.Version, DevVersion)
	}
	if t.Origin.Digest == "" {
		t.Origin.Digest = treeDigest(data, t.files, t.baseline)
	}
	return t, nil
}

// TreeDigest is the content digest of a template tree: template.yaml,
// files/ and baseline/, and nothing else, so a template's README, changelog
// or patchy.yaml can change without changing what it renders. It is
// "sha256:" and the hex sha256 of one line per file, sorted by path:
//
//	<hex sha256 of content> <octal mode> <path>\n
func TreeDigest(fsys fs.FS) (string, error) {
	data, err := fs.ReadFile(fsys, ManifestFile)
	if err != nil {
		return "", err
	}
	files, err := readTree(fsys, FilesDir)
	if err != nil {
		return "", err
	}
	baseline, err := readTree(fsys, BaselineDir)
	if err != nil {
		return "", err
	}
	return treeDigest(data, files, baseline), nil
}

// treeDigest computes [TreeDigest] over already-read parts.
func treeDigest(manifest []byte, files, baseline []File) string {
	all := make([]File, 0, 1+len(files)+len(baseline))
	all = append(all, File{Path: ManifestFile, Mode: 0o644, Data: manifest})
	for _, f := range files {
		all = append(all, File{Path: FilesDir + "/" + f.Path, Mode: f.Mode, Data: f.Data})
	}
	for _, f := range baseline {
		all = append(all, File{Path: BaselineDir + "/" + f.Path, Mode: f.Mode, Data: f.Data})
	}
	slices.SortFunc(all, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	for _, f := range all {
		sum := sha256.Sum256(f.Data)
		_, _ = fmt.Fprintf(h, "%s %o %s\n", hex.EncodeToString(sum[:]), f.Mode, f.Path)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// readTree reads every regular file under dir, with paths relative to dir,
// sorted. It returns nil when dir does not exist. Symlinks and other
// non-regular files are refused: a template's output is plain files.
func readTree(fsys fs.FS, dir string) ([]File, error) {
	info, err := fs.Stat(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	files := []File{}
	err = fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files are supported, not %s", p, d.Type())
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		files = append(files, File{Path: strings.TrimPrefix(p, dir+"/"), Mode: gitMode(info.Mode()), Data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

// gitMode normalises a file mode the way git tracks it: executable or not.
func gitMode(m fs.FileMode) fs.FileMode {
	if m.Perm()&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// checkOutputPath rejects output paths that could escape the target or
// clobber what ktiro or git own.
func checkOutputPath(p string) error {
	switch {
	case !fs.ValidPath(p) || p == ".":
		return fmt.Errorf("invalid output path %q", p)
	case p == LockPath:
		return fmt.Errorf("output path %s is reserved for the lock", p)
	case slices.Contains(strings.Split(path.Dir(p), "/"), ".git") || path.Base(p) == ".git":
		return fmt.Errorf("output path %s is inside .git", p)
	}
	return nil
}
