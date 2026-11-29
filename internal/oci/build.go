// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// BuildResult describes a built template tree.
type BuildResult struct {
	// Name and Version are the template's metadata.
	Name, Version string
	// Baseline is the vendored baseline, nil when there is none.
	Baseline *template.Baseline
	// Commit is the commit the baseline's ref resolved to.
	Commit string
	// Dropped lists the baseline's symlinks and submodules, left out.
	Dropped []string
	// Excluded lists the baseline paths baseline.exclude left out.
	Excluded []string
	// Digest is the tree's [template.TreeDigest].
	Digest string
}

// Build writes the tree a template's artifact packages into out, which must
// be empty or absent: the source directory as it is (template.yaml and
// files/, which the engine renders, and the README, CHANGELOG and examples
// beside them), with the manifest's baseline {git, ref} fetched and vendored
// into baseline/, less the paths its exclude globs match, which therefore
// never reach the artifact. Only regular files are copied, and a .git is
// skipped. The result loads as a template, which Build checks before
// returning. A source that already has a baseline/ is refused: the build
// vendors it.
func Build(ctx context.Context, src, out string, fetcher BaselineFetcher) (*BuildResult, error) {
	srcFS := os.DirFS(src)
	data, err := fs.ReadFile(srcFS, template.ManifestFile)
	if err != nil {
		return nil, fmt.Errorf("build %s: %w", src, err)
	}
	m, err := template.ParseManifest(data)
	if err != nil {
		return nil, fmt.Errorf("build %s: %w", src, err)
	}
	if _, err := fs.Stat(srcFS, template.BaselineDir); err == nil {
		return nil, fmt.Errorf("build %s: %s/ is vendored by the build; remove it from the source",
			src, template.BaselineDir)
	}
	if err := emptyDir(out); err != nil {
		return nil, err
	}
	dst, err := os.OpenRoot(out)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dst.Close() }()
	if err := copyTree(srcFS, ".", dst); err != nil {
		return nil, fmt.Errorf("build %s: %w", src, err)
	}
	res := &BuildResult{Name: m.Metadata.Name, Baseline: m.Baseline}
	if m.Baseline != nil {
		if fetcher == nil {
			fetcher = GitFetcher{}
		}
		fetched, err := fetcher.Fetch(ctx, m.Baseline.Git, m.Baseline.Ref)
		if err != nil {
			return nil, fmt.Errorf("build %s: %w", src, err)
		}
		res.Commit = fetched.Commit
		for _, p := range fetched.Dropped {
			if m.Baseline.Excludes(p) {
				res.Excluded = append(res.Excluded, p)
			} else {
				res.Dropped = append(res.Dropped, p)
			}
		}
		for _, f := range fetched.Files {
			if !fs.ValidPath(f.Path) || f.Path == "." {
				return nil, fmt.Errorf("build %s: baseline file %q: invalid path", src, f.Path)
			}
			if m.Baseline.Excludes(f.Path) {
				res.Excluded = append(res.Excluded, f.Path)
				continue
			}
			f.Path = path.Join(template.BaselineDir, f.Path)
			if err := writeTreeFile(dst, f); err != nil {
				return nil, fmt.Errorf("build %s: %w", src, err)
			}
		}
	}
	slices.Sort(res.Excluded)
	t, err := template.Load(ctx, template.DirSource{Dir: out})
	if err != nil {
		return nil, fmt.Errorf("build %s: the built tree does not load: %w", src, err)
	}
	res.Version, res.Digest = t.Origin.Version, t.Origin.Digest
	return res, nil
}

// emptyDir creates dir, or checks that it is an empty directory.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dir, 0o755)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("%s is not empty", dir)
	}
	return nil
}

// copyTree copies the regular files under dir in fsys into dst, keeping
// paths. A missing dir copies nothing.
func copyTree(fsys fs.FS, dir string, dst *os.Root) error {
	if _, err := fs.Stat(fsys, dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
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
		return writeTreeFile(dst, template.File{Path: p, Mode: normalMode(info.Mode()), Data: data})
	})
}

// writeTreeFile writes one file under dst, creating its directories.
func writeTreeFile(dst *os.Root, f template.File) error {
	if !fs.ValidPath(f.Path) {
		return fmt.Errorf("invalid path %q", f.Path)
	}
	p := filepath.FromSlash(f.Path)
	if err := dst.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := dst.WriteFile(p, f.Data, f.Mode); err != nil {
		return err
	}
	return dst.Chmod(p, f.Mode)
}

// WriteFS writes every regular file of fsys into dir, which must be empty
// or absent: an unpacked artifact, for `ktiro template pull`.
func WriteFS(fsys fs.FS, dir string) (int, error) {
	if err := emptyDir(dir); err != nil {
		return 0, err
	}
	dst, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = dst.Close() }()
	n := 0
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files are supported", p)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		n++
		return writeTreeFile(dst, template.File{Path: p, Mode: normalMode(info.Mode()), Data: data})
	})
	return n, err
}
