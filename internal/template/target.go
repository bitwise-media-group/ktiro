// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// Every access to a target repository goes through an os.Root, so neither a
// hostile template path nor a symlink already in the repository can make
// ktiro read or write outside it.

// targetFile is what a target repository holds at a template output path.
type targetFile struct {
	file  *File  // nil when absent or not a regular file
	block string // why the path cannot be merged, e.g. it is a directory
}

// readTarget reads the file at p in root.
func readTarget(root *os.Root, p string) (targetFile, error) {
	name := filepath.FromSlash(p)
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return targetFile{}, nil
	}
	if err != nil {
		return targetFile{}, err
	}
	if !info.Mode().IsRegular() {
		return targetFile{block: fmt.Sprintf("the target has a %s here, not a regular file", describeType(info.Mode()))},
			nil
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return targetFile{}, err
	}
	return targetFile{file: &File{Path: p, Mode: gitMode(info.Mode()), Data: data}}, nil
}

// describeType names a non-regular file type.
func describeType(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "directory"
	case m&fs.ModeSymlink != 0:
		return "symlink"
	default:
		return "special file"
	}
}

// writeFile writes f into root atomically: a temporary file beside it, then
// a rename.
func writeFile(root *os.Root, f File) error {
	name := filepath.FromSlash(f.Path)
	if dir := filepath.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("write %s: %w", f.Path, err)
		}
	}
	tmp := name + ".ktiro-tmp"
	if err := root.WriteFile(tmp, f.Data, f.Mode); err != nil {
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	// WriteFile's mode is subject to the umask and ignored for an existing
	// file; set it exactly.
	if err := root.Chmod(tmp, f.Mode); err != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	if err := root.Rename(tmp, name); err != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("write %s: %w", f.Path, err)
	}
	return nil
}

// removeFile deletes p from root, then any directories that leaves empty.
func removeFile(root *os.Root, p string) error {
	if err := root.Remove(filepath.FromSlash(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete %s: %w", p, err)
	}
	for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
		if root.Remove(filepath.FromSlash(dir)) != nil {
			break // not empty, so neither are its parents
		}
	}
	return nil
}
