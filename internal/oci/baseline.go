// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// commitRef matches a full commit SHA, which a shallow single-ref clone
// cannot ask for by name.
var commitRef = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Fetched is a baseline repository's tree at one ref.
type Fetched struct {
	// Commit is the commit the ref resolved to.
	Commit string
	// Files are the tree's regular files, paths relative to its root.
	Files []template.File
	// Dropped lists the symlinks and submodules left out: the template
	// engine and the Flux artifact take regular files only, so a template's
	// bootstrap recreates them (as template-vendor.sh did).
	Dropped []string
}

// BaselineFetcher fetches a git repository's tree at one ref.
type BaselineFetcher interface {
	// Fetch returns repo's tree at ref.
	Fetch(ctx context.Context, repo, ref string) (*Fetched, error)
}

// GitFetcher fetches baselines with go-git, in memory and with no git
// installation: a depth-1 clone of exactly the tag or branch named (a
// commit SHA clones the default history and checks it out instead).
type GitFetcher struct{}

// Fetch implements [BaselineFetcher].
func (GitFetcher) Fetch(ctx context.Context, repo, ref string) (*Fetched, error) {
	var (
		r   *git.Repository
		err error
	)
	if commitRef.MatchString(ref) {
		r, err = git.CloneContext(ctx, memory.NewStorage(), nil, &git.CloneOptions{URL: repo, Tags: git.NoTags})
	} else {
		for _, name := range []plumbing.ReferenceName{plumbing.NewTagReferenceName(ref),
			plumbing.NewBranchReferenceName(ref)} {
			r, err = git.CloneContext(ctx, memory.NewStorage(), nil, &git.CloneOptions{
				URL: repo, ReferenceName: name, SingleBranch: true, Depth: 1, Tags: git.NoTags,
			})
			if !errors.Is(err, git.NoMatchingRefSpecError{}) && !errors.Is(err, plumbing.ErrReferenceNotFound) {
				break
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("baseline %s@%s: %w", repo, ref, err)
	}
	hash := plumbing.NewHash(ref)
	if !commitRef.MatchString(ref) {
		head, err := r.Head()
		if err != nil {
			return nil, fmt.Errorf("baseline %s@%s: %w", repo, ref, err)
		}
		hash = head.Hash()
	}
	commit, err := peelCommit(r, hash)
	if err != nil {
		return nil, fmt.Errorf("baseline %s@%s: %w", repo, ref, err)
	}
	f, err := treeFiles(commit)
	if err != nil {
		return nil, fmt.Errorf("baseline %s@%s: %w", repo, ref, err)
	}
	f.Commit = commit.Hash.String()
	return f, nil
}

// peelCommit follows annotated tags to the commit they name.
func peelCommit(r *git.Repository, h plumbing.Hash) (*object.Commit, error) {
	for range 10 {
		obj, err := r.Object(plumbing.AnyObject, h)
		if err != nil {
			return nil, err
		}
		switch o := obj.(type) {
		case *object.Commit:
			return o, nil
		case *object.Tag:
			h = o.Target
		default:
			return nil, fmt.Errorf("%s is a %s, not a commit", h, obj.Type())
		}
	}
	return nil, fmt.Errorf("%s: too many nested tags", h)
}

// treeFiles reads a commit's regular files. A template's output is plain
// files, so symlinks and submodules are dropped and listed.
func treeFiles(c *object.Commit) (*Fetched, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	out := &Fetched{}
	walker := object.NewTreeWalker(tree, true, nil)
	defer walker.Close()
	for {
		name, entry, err := walker.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		var mode fs.FileMode
		switch entry.Mode {
		case filemode.Dir:
			continue
		case filemode.Regular, filemode.Deprecated:
			mode = 0o644
		case filemode.Executable:
			mode = 0o755
		case filemode.Symlink, filemode.Submodule:
			out.Dropped = append(out.Dropped, name)
			continue
		default:
			return nil, fmt.Errorf("%s: unsupported git file mode %s", name, entry.Mode)
		}
		blob, err := tree.TreeEntryFile(&entry)
		if err != nil {
			return nil, err
		}
		data, err := blob.Contents()
		if err != nil {
			return nil, err
		}
		out.Files = append(out.Files, template.File{Path: name, Mode: mode, Data: []byte(data)})
	}
	return out, nil
}
