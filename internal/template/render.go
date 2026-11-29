// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// tmplSuffix is stripped from a rendered file's name.
const tmplSuffix = ".tmpl"

// File is one file of rendered output.
type File struct {
	// Path is slash-separated and relative to the output root.
	Path string
	// Mode is 0o644 or 0o755.
	Mode fs.FileMode
	// Data is the file's content.
	Data []byte
}

// Rendering is a template rendered with a set of inputs.
type Rendering struct {
	// Template is the template rendered.
	Template *Template
	// Files is the output, sorted by path.
	Files []File
	// Entry is the lock entry recording this render.
	Entry LockEntry
}

// Render loads src and renders it with in.
func Render(ctx context.Context, src Source, in Inputs) (*Rendering, error) {
	t, err := Load(ctx, src)
	if err != nil {
		return nil, err
	}
	files, err := t.Render(ctx, in)
	if err != nil {
		return nil, err
	}
	entry, err := t.lockEntry(in)
	if err != nil {
		return nil, err
	}
	return &Rendering{Template: t, Files: files, Entry: entry}, nil
}

// Render validates in and renders the template: the baseline less its
// excluded files, with its rewrites applied, overlaid by files/. The output is sorted by path and
// depends only on the template and in.
func (t *Template) Render(ctx context.Context, in Inputs) ([]File, error) {
	if err := t.ValidateInputs(in); err != nil {
		return nil, fmt.Errorf("template %s: %w", t.Manifest.Metadata.Name, err)
	}
	data, err := exposed(map[string]any(in))
	if err != nil {
		return nil, err
	}
	out := make(map[string]File, len(t.baseline)+len(t.files))
	if len(t.baseline) > 0 {
		rw, err := t.rewriter(data)
		if err != nil {
			return nil, err
		}
		for _, f := range t.baseline {
			if t.Manifest.Baseline.Excludes(f.Path) {
				continue
			}
			if !isBinary(f.Data) && rw != nil {
				f.Data = []byte(rw.Replace(string(f.Data)))
			}
			out[f.Path] = f
		}
	}
	fromFiles := make(map[string]string, len(t.files)) // output path -> files/ path
	for _, f := range t.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		src := f.Path
		if t.Manifest.renders(src) {
			if f.Data, err = execute(FilesDir+"/"+src, f.Data, data); err != nil {
				return nil, err
			}
			f.Path = strings.TrimSuffix(src, tmplSuffix)
		}
		if prev, dup := fromFiles[f.Path]; dup {
			return nil, fmt.Errorf("%s/%s and %s/%s both render to %s", FilesDir, prev, FilesDir, src, f.Path)
		}
		fromFiles[f.Path] = src
		out[f.Path] = f
	}
	files := make([]File, 0, len(out))
	for _, f := range out {
		if err := checkOutputPath(f.Path); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

// rewriter builds the one-pass replacer for the manifest's rewrites, each
// `to` rendered against data. It returns nil when there are none.
func (t *Template) rewriter(data any) (*strings.Replacer, error) {
	if len(t.Manifest.Rewrites) == 0 {
		return nil, nil
	}
	pairs := make([]string, 0, 2*len(t.Manifest.Rewrites))
	for i, rw := range t.Manifest.Rewrites {
		to, err := execute(fmt.Sprintf("rewrites[%d].to", i), []byte(rw.To), data)
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, rw.From, string(to))
	}
	return strings.NewReplacer(pairs...), nil
}

// lockEntry records rendering t with in.
func (t *Template) lockEntry(in Inputs) (LockEntry, error) {
	if in == nil {
		in = Inputs{}
	}
	hash, err := in.Hash()
	if err != nil {
		return LockEntry{}, err
	}
	return LockEntry{
		Name:       t.Manifest.Metadata.Name,
		Version:    t.Origin.Version,
		Digest:     t.Origin.Digest,
		Source:     t.Origin.Source,
		Channel:    t.Origin.Channel,
		Trust:      t.Origin.Trust,
		Inputs:     in,
		InputsHash: hash,
	}, nil
}

// execute renders one template file.
func execute(name string, src []byte, data any) ([]byte, error) {
	tmpl, err := newTextTemplate(name).Parse(string(src))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// isBinary reports whether data is binary: it contains a NUL byte.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}

// Write writes the rendered files into dir, creating it if needed, and
// records the render in dir's .ktiro/template.lock. Files already in dir
// that the template does not produce are left alone.
func (r *Rendering) Write(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	lock, err := readLock(root)
	if err != nil {
		return err
	}
	for _, f := range r.Files {
		if err := writeFile(root, f); err != nil {
			return err
		}
	}
	lock.Set(r.Entry)
	return writeLock(root, lock)
}
