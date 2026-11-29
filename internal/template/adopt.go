// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrNotAdoptable reports a target that differs from the template's render
// on at least one rendered path, so it cannot be adopted as the template's
// baseline.
var ErrNotAdoptable = errors.New("the target is not the template's render")

// Mismatch is one rendered path the target does not match.
type Mismatch struct {
	// Path is slash-separated and relative to the target.
	Path string
	// Reason says how it differs: missing, content differs, or the
	// target's non-regular file there.
	Reason string
}

// Adoption is the outcome of checking a target against a render.
type Adoption struct {
	// Entry is the lock entry an adoption records, Adopted set.
	Entry LockEntry
	// Files is the number of rendered paths compared.
	Files int
	// Mismatches lists the rendered paths the target does not match,
	// sorted; empty when it matches.
	Mismatches []Mismatch
}

// Err is nil when the target matches, and otherwise wraps
// [ErrNotAdoptable], listing the differing paths.
func (a *Adoption) Err() error {
	if len(a.Mismatches) == 0 {
		return nil
	}
	paths := make([]string, len(a.Mismatches))
	for i, m := range a.Mismatches {
		paths[i] = m.Path + " (" + m.Reason + ")"
	}
	return fmt.Errorf("%w: %s %d of %d rendered paths differ: %s", ErrNotAdoptable, a.Entry.Name,
		len(a.Mismatches), a.Files, strings.Join(paths, ", "))
}

// CheckAdoption renders src with in and compares the target with the
// render byte for byte on every rendered path. Files the template does not
// produce are ignored, and nothing is written. It errors only when the
// render or reading the target fails: mismatches are in the result.
func CheckAdoption(ctx context.Context, src Source, in Inputs, targetDir string) (*Adoption, error) {
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return checkAdoption(ctx, src, in, root)
}

// Adopt records in the target's lock that the target is src's render with
// in, an entry with Adopted set, after checking it byte for byte as
// [CheckAdoption] does. A target that differs is refused with
// [ErrNotAdoptable] and its lock left alone.
func Adopt(ctx context.Context, src Source, in Inputs, targetDir string) (*Adoption, error) {
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	a, err := checkAdoption(ctx, src, in, root)
	if err != nil {
		return nil, err
	}
	if err := a.Err(); err != nil {
		return a, err
	}
	lock, err := readLock(root)
	if err != nil {
		return nil, err
	}
	lock.Set(a.Entry)
	return a, writeLock(root, lock)
}

// checkAdoption is CheckAdoption within an open root.
func checkAdoption(ctx context.Context, src Source, in Inputs, root *os.Root) (*Adoption, error) {
	r, err := Render(ctx, src, in)
	if err != nil {
		return nil, err
	}
	a := &Adoption{Entry: r.Entry, Files: len(r.Files)}
	a.Entry.Adopted = true
	for _, f := range r.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cur, err := readTarget(root, f.Path)
		if err != nil {
			return nil, err
		}
		switch {
		case cur.block != "":
			a.Mismatches = append(a.Mismatches, Mismatch{Path: f.Path, Reason: cur.block})
		case cur.file == nil:
			a.Mismatches = append(a.Mismatches, Mismatch{Path: f.Path, Reason: "missing"})
		case !bytes.Equal(cur.file.Data, f.Data):
			a.Mismatches = append(a.Mismatches, Mismatch{Path: f.Path, Reason: "content differs"})
		}
	}
	return a, nil
}
