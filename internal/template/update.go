// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// ErrBaseMismatch reports a base template that is not the one the target's
// lock says it was rendered from, so a three-way merge against it would
// misattribute changes.
var ErrBaseMismatch = errors.New("base template does not match the target's lock")

// AdoptedError reports an update or plan of a template whose lock entry is
// adopted: the repository is the template's baseline, so there is nothing
// to merge into it.
type AdoptedError struct {
	// Name is the template's name.
	Name string
}

func (e *AdoptedError) Error() string {
	return e.Name + " is adopted: this repository is the template's baseline"
}

// Action is what an update does, or did, to one file of the target.
type Action string

// Actions, as M5 reads them from a [Result].
const (
	// ActionAdded creates a file the target does not have.
	ActionAdded Action = "added"
	// ActionModified changes a file, merging upstream changes into it.
	ActionModified Action = "modified"
	// ActionDeleted removes a file the template no longer produces.
	ActionDeleted Action = "deleted"
	// ActionConflict marks a file both sides changed incompatibly.
	ActionConflict Action = "conflict"
	// ActionUnchanged leaves a file as it is: upstream did not change it,
	// or the target already has the change.
	ActionUnchanged Action = "unchanged"
)

// FileResult is the outcome for one template output path.
type FileResult struct {
	// Path is slash-separated and relative to the target.
	Path string
	// Action is what the update does to the file.
	Action Action
	// Reason explains a conflict, e.g. "deleted here, modified upstream".
	Reason string

	current *File // the target's file before the update; nil if absent
	merged  *File // after; nil if absent
}

// Result is the outcome of a three-way update. A clean result lets M5 raise
// a fast-path intent; a conflicted one, a normal intent.
type Result struct {
	// Clean reports that no file is in conflict.
	Clean bool
	// Files has every path the base or next template produces, sorted.
	Files []FileResult
	// Entry is the lock entry the update records for next, including the
	// conflicted paths.
	Entry LockEntry
}

// Conflicts returns the conflicted paths, sorted.
func (r *Result) Conflicts() []string {
	var out []string
	for _, f := range r.Files {
		if f.Action == ActionConflict {
			out = append(out, f.Path)
		}
	}
	return out
}

// Plan works out what [Update] would do, without writing anything.
//
// base is the template version the target was rendered from, next the
// version to move to; both are rendered with in, the inputs recorded in the
// target's lock. When the lock has an entry for the template, base's digest
// must match it ([ErrBaseMismatch]). A nil base plans a two-way update
// instead: every file next produces is taken as it is, so the result shows
// how the target differs from next.
//
// [WithInputs] supplies inputs next needs that the lock does not have, or
// changes recorded ones: base still renders with in, the inputs the target
// was rendered from, and next with the override merged over them.
func Plan(ctx context.Context, base, next Source, in Inputs, targetDir string, opts ...UpdateOption) (*Result, error) {
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	res, _, err := plan(ctx, base, next, in, root, newUpdateConfig(opts))
	return res, err
}

// Update three-way merges the change from base to next into the target
// directory: files only upstream changed are updated, files only the target
// changed are kept, text files both changed are merged line by line, and
// incompatible changes become conflicts. Files outside the template's
// output are never touched.
//
// The lock entry always moves to next, even with conflicts, and then lists
// the conflicted paths in its conflicts field: the tree now holds next's
// changes, so a later update must merge from next, and the list tells
// tooling and reviewers what is left to resolve. With [WithInputs], the
// entry records the merged inputs next was rendered with.
func Update(ctx context.Context, base, next Source, in Inputs, targetDir string,
	opts ...UpdateOption) (*Result, error) {
	if base == nil {
		return nil, errors.New("update needs the base template the target was rendered from")
	}
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	res, lock, err := plan(ctx, base, next, in, root, newUpdateConfig(opts))
	if err != nil {
		return nil, err
	}
	for _, f := range res.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := apply(root, f); err != nil {
			return nil, err
		}
	}
	lock.Set(res.Entry)
	if err := writeLock(root, lock); err != nil {
		return nil, err
	}
	return res, nil
}

// UpdateOption tunes [Plan] and [Update].
type UpdateOption func(*updateConfig)

// updateConfig is the options applied.
type updateConfig struct {
	override Inputs
}

// newUpdateConfig applies opts.
func newUpdateConfig(opts []UpdateOption) updateConfig {
	var cfg updateConfig
	for _, o := range opts {
		o(&cfg)
	}
	return cfg
}

// WithInputs deep-merges override over the locked inputs for the next
// version only ([MergeInputs]): a new required input, or a changed value.
// The base version keeps rendering with the locked inputs, which is what
// the target was rendered from, so the change shows up as an upstream
// change and merges like one.
func WithInputs(override Inputs) UpdateOption {
	return func(c *updateConfig) { c.override = override }
}

// NextInputsError reports inputs that do not satisfy the next template
// version: typically a version that added a required input the lock cannot
// have. It wraps [ErrInvalidInputs]; supply the inputs with [WithInputs].
type NextInputsError struct {
	// Problems lists each failure as "<path>: <problem>" ([InputProblems]).
	Problems []string
	// Err is the validation error.
	Err error
}

func (e *NextInputsError) Error() string {
	if len(e.Problems) == 0 {
		return "next: " + e.Err.Error()
	}
	return "the inputs do not satisfy the next template version: " + strings.Join(e.Problems, "; ")
}

func (e *NextInputsError) Unwrap() error { return e.Err }

// apply writes one file's merge result.
func apply(root *os.Root, f FileResult) error {
	switch {
	case f.merged == nil && f.current != nil:
		return removeFile(root, f.Path)
	case f.merged != nil && !sameFile(f.merged, f.current):
		return writeFile(root, *f.merged)
	}
	return nil
}

// plan renders both versions and merges them file by file against root. It
// also returns the target's lock, for Update to write.
func plan(ctx context.Context, base, next Source, in Inputs, root *os.Root, cfg updateConfig) (*Result, *Lock, error) {
	nextIn := in
	if cfg.override != nil {
		nextIn = MergeInputs(in, cfg.override)
	}
	nr, err := Render(ctx, next, nextIn)
	if errors.Is(err, ErrInvalidInputs) {
		return nil, nil, &NextInputsError{Problems: InputProblems(err), Err: err}
	}
	if err != nil {
		return nil, nil, err
	}
	name := nr.Template.Manifest.Metadata.Name
	lock, err := readLock(root)
	if err != nil {
		return nil, nil, err
	}
	if e, ok := lock.Entry(name); ok && e.Adopted {
		return nil, nil, &AdoptedError{Name: name}
	}
	labels := mergeLabels{ours: "current", theirs: "next " + name + "@" + nr.Entry.Version}
	var baseFiles map[string]*File
	if base != nil {
		br, err := Render(ctx, base, in)
		if err != nil {
			return nil, nil, fmt.Errorf("base: %w", err)
		}
		if got := br.Template.Manifest.Metadata.Name; got != name {
			return nil, nil, fmt.Errorf("base template is %s but next is %s", got, name)
		}
		if e, ok := lock.Entry(name); ok && e.Digest != br.Entry.Digest {
			return nil, nil, fmt.Errorf("%w: %s locks %s %s, the base is %s", ErrBaseMismatch,
				LockPath, name, e.Digest, br.Entry.Digest)
		}
		baseFiles = byPath(br.Files)
		labels.base = "base " + name + "@" + br.Entry.Version
	}
	nextFiles := byPath(nr.Files)

	paths := make([]string, 0, len(baseFiles)+len(nextFiles))
	for p := range baseFiles {
		paths = append(paths, p)
	}
	for p := range nextFiles {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)

	res := &Result{Clean: true, Files: make([]FileResult, 0, len(paths))}
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		cur, err := readTarget(root, p)
		if err != nil {
			return nil, nil, err
		}
		b := baseFiles[p]
		if base == nil {
			b = cur.file // two-way: the target is its own base
		}
		fr := mergeFile(p, b, cur, nextFiles[p], labels)
		if fr.Action == ActionConflict {
			res.Clean = false
		}
		res.Files = append(res.Files, fr)
	}
	res.Entry = nr.Entry
	res.Entry.Conflicts = res.Conflicts()
	return res, lock, nil
}

// mergeFile merges one path: b is the base template's file, cur what the
// target has, n the next template's file. A nil file is absent.
func mergeFile(p string, b *File, cur targetFile, n *File, labels mergeLabels) FileResult {
	t := cur.file
	fr := FileResult{Path: p, current: t, merged: t}
	conflict := func(reason string, merged *File) FileResult {
		fr.Action, fr.Reason, fr.merged = ActionConflict, reason, merged
		return fr
	}
	switch {
	case cur.block != "":
		return conflict(cur.block, nil)
	case sameFile(b, n):
		fr.Action = ActionUnchanged // upstream did not change it
		return fr
	case n == nil: // deleted upstream
		switch {
		case t == nil:
			fr.Action = ActionUnchanged
		case bytes.Equal(t.Data, b.Data):
			fr.Action, fr.merged = ActionDeleted, nil
		default:
			return conflict("deleted upstream, modified here", t)
		}
		return fr
	case t == nil:
		if b != nil {
			// As git does for a modify/delete conflict, restore the file so
			// the conflict shows in the tree.
			return conflict("deleted here, modified upstream", n)
		}
		fr.Action, fr.merged = ActionAdded, n
		return fr
	}

	merged, reason := mergeContent(b, t, n, labels)
	if reason != "" {
		return conflict(reason, merged)
	}
	fr.merged = merged
	fr.Action = ActionModified
	if sameFile(merged, t) {
		fr.Action = ActionUnchanged
	}
	return fr
}

// mergeContent merges a file present in the target and in next; b, the
// base's, may be absent. A conflict returns its reason, with the file to
// leave in the target: the target's own for a binary, the merge with
// conflict markers for text.
func mergeContent(b, t, n *File, labels mergeLabels) (*File, string) {
	merged := &File{Path: t.Path, Mode: mergeMode(b, t, n)}
	var bd []byte
	if b != nil {
		bd = b.Data
	}
	switch {
	case bytes.Equal(t.Data, n.Data):
		merged.Data = t.Data
	case b != nil && bytes.Equal(t.Data, bd):
		merged.Data = n.Data
	case b != nil && bytes.Equal(n.Data, bd):
		merged.Data = t.Data
	case isBinary(t.Data) || isBinary(n.Data) || isBinary(bd):
		if b == nil {
			return t, "binary file added both here and upstream"
		}
		return t, "binary file changed both here and upstream"
	default:
		data, clean := merge3(string(bd), string(t.Data), string(n.Data), labels)
		merged.Data = []byte(data)
		if !clean {
			if b == nil {
				return merged, "added both here and upstream"
			}
			return merged, "changed both here and upstream"
		}
	}
	return merged, ""
}

// mergeMode keeps a mode the target changed, else takes next's.
func mergeMode(b, t, n *File) os.FileMode {
	if b != nil && t.Mode != b.Mode {
		return t.Mode
	}
	return n.Mode
}

// sameFile reports whether two files, either possibly absent, are equal in
// content and mode.
func sameFile(x, y *File) bool {
	if x == nil || y == nil {
		return x == y
	}
	return x.Mode == y.Mode && bytes.Equal(x.Data, y.Data)
}

// byPath indexes files by path.
func byPath(files []File) map[string]*File {
	m := make(map[string]*File, len(files))
	for i := range files {
		m[files[i].Path] = &files[i]
	}
	return m
}

// WriteDiff writes the update as a git-style unified diff, from the
// target's current files to the result: what Update writes, or wrote.
// Conflicted files appear with their markers.
func (r *Result) WriteDiff(w io.Writer) error {
	for _, f := range r.Files {
		if sameFile(f.current, f.merged) {
			continue
		}
		if err := writeFileDiff(w, f.Path, f.current, f.merged); err != nil {
			return err
		}
	}
	return nil
}

// writeFileDiff writes one file's diff, headers first.
func writeFileDiff(w io.Writer, p string, from, to *File) error {
	var h strings.Builder
	fmt.Fprintf(&h, "diff --git a/%s b/%s\n", p, p)
	oldName, newName := "a/"+p, "b/"+p
	switch {
	case from == nil:
		fmt.Fprintf(&h, "new file mode 100%o\n", to.Mode)
		oldName = "/dev/null"
	case to == nil:
		fmt.Fprintf(&h, "deleted file mode 100%o\n", from.Mode)
		newName = "/dev/null"
	case from.Mode != to.Mode:
		fmt.Fprintf(&h, "old mode 100%o\nnew mode 100%o\n", from.Mode, to.Mode)
	}
	var a, b []byte
	if from != nil {
		a = from.Data
	}
	if to != nil {
		b = to.Data
	}
	switch {
	case bytes.Equal(a, b):
		// A mode change only.
	case isBinary(a) || isBinary(b):
		fmt.Fprintf(&h, "Binary files %s and %s differ\n", oldName, newName)
	default:
		fmt.Fprintf(&h, "--- %s\n+++ %s\n", oldName, newName)
	}
	if _, err := io.WriteString(w, h.String()); err != nil {
		return err
	}
	if bytes.Equal(a, b) || isBinary(a) || isBinary(b) {
		return nil
	}
	return writeUnified(w, string(a), string(b))
}
