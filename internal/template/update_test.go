// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// updateInputs are the inputs every update case renders with; greeting.txt
// shows both versions re-rendered with them.
var updateInputs = Inputs{"org": "acme"}

// updateTemplate builds version of the "app" template from files/-relative
// files, plus a rendered greeting. A path's trailing " 0755" is its mode.
func updateTemplate(version string, files map[string]string) FSSource {
	manifest := minimalManifest("app", "  version: "+version,
		"inputs: {type: object, additionalProperties: false, required: [org], properties: {org: {type: string}}}",
		"render: ['*.tmpl']")
	all := map[string]string{"files/greeting.txt.tmpl": "hello {{ .Org }}\n"}
	for p, data := range files {
		all["files/"+p] = data
	}
	return mapSource(manifest, all)
}

// renderInto renders src into a new directory and returns it.
func renderInto(t *testing.T, src Source) string {
	t.Helper()
	dir := t.TempDir()
	r, err := Render(context.Background(), src, updateInputs)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// treeOf reads dir, less the lock, as path -> content, with " 0755" on
// executable paths.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	for _, f := range readDirFiles(t, dir) {
		if f.name == LockPath {
			continue
		}
		name := f.name
		if f.mode == 0o755 {
			name += " 0755"
		}
		tree[name] = f.data
	}
	return tree
}

// del marks a path the user deletes.
const del = "\x00delete"

func TestUpdate(t *testing.T) {
	const seven = "1\n2\n3\n4\n5\n6\n7\n"
	tests := []struct {
		name       string
		base, next map[string]string
		edits      map[string]string // the user's changes after rendering base; del deletes
		want       map[string]string // the whole tree afterwards, less greeting.txt and the lock
		actions    map[string]Action // the paths to check
		clean      bool
	}{
		{
			name: "upstream-only change", clean: true,
			base: map[string]string{"a.txt": "1\n2\n3\n"}, next: map[string]string{"a.txt": "1\n2\nthree\n"},
			want:    map[string]string{"a.txt": "1\n2\nthree\n"},
			actions: map[string]Action{"a.txt": ActionModified, "greeting.txt": ActionUnchanged},
		},
		{
			name: "user-only change is kept", clean: true,
			base: map[string]string{"a.txt": "1\n2\n3\n"}, next: map[string]string{"a.txt": "1\n2\n3\n"},
			edits:   map[string]string{"a.txt": "1\nmine\n3\n"},
			want:    map[string]string{"a.txt": "1\nmine\n3\n"},
			actions: map[string]Action{"a.txt": ActionUnchanged},
		},
		{
			name: "both changed apart merge", clean: true,
			base: map[string]string{"a.txt": seven}, next: map[string]string{"a.txt": "1\n2\n3\n4\n5\n6\nseven\n"},
			edits:   map[string]string{"a.txt": "one\n2\n3\n4\n5\n6\n7\n"},
			want:    map[string]string{"a.txt": "one\n2\n3\n4\n5\n6\nseven\n"},
			actions: map[string]Action{"a.txt": ActionModified},
		},
		{
			name: "same change on both sides", clean: true,
			base: map[string]string{"a.txt": "a\n"}, next: map[string]string{"a.txt": "b\n"},
			edits:   map[string]string{"a.txt": "b\n"},
			want:    map[string]string{"a.txt": "b\n"},
			actions: map[string]Action{"a.txt": ActionUnchanged},
		},
		{
			name: "overlapping change conflicts",
			base: map[string]string{"a.txt": "a\nb\nc\n"}, next: map[string]string{"a.txt": "a\ntheirs\nc\n"},
			edits: map[string]string{"a.txt": "a\nmine\nc\n"},
			want: map[string]string{"a.txt": "a\n<<<<<<< current\nmine\n||||||| base app@1.0.0\nb\n=======\n" +
				"theirs\n>>>>>>> next app@1.1.0\nc\n"},
			actions: map[string]Action{"a.txt": ActionConflict},
		},
		{
			name: "upstream delete", clean: true,
			base: map[string]string{"old/x.txt": "x\n", "a.txt": "a\n"}, next: map[string]string{"a.txt": "a\n"},
			want:    map[string]string{"a.txt": "a\n"},
			actions: map[string]Action{"old/x.txt": ActionDeleted},
		},
		{
			name: "upstream delete of a file the user changed conflicts",
			base: map[string]string{"x.txt": "x\n"}, next: map[string]string{},
			edits:   map[string]string{"x.txt": "mine\n"},
			want:    map[string]string{"x.txt": "mine\n"},
			actions: map[string]Action{"x.txt": ActionConflict},
		},
		{
			name: "user delete against upstream modify conflicts",
			base: map[string]string{"a.txt": "a\n"}, next: map[string]string{"a.txt": "b\n"},
			edits:   map[string]string{"a.txt": del},
			want:    map[string]string{"a.txt": "b\n"},
			actions: map[string]Action{"a.txt": ActionConflict},
		},
		{
			name: "user delete of a file upstream left alone stays deleted", clean: true,
			base: map[string]string{"a.txt": "a\n"}, next: map[string]string{"a.txt": "a\n"},
			edits:   map[string]string{"a.txt": del},
			want:    map[string]string{},
			actions: map[string]Action{"a.txt": ActionUnchanged},
		},
		{
			name: "new upstream file", clean: true,
			base: map[string]string{}, next: map[string]string{"docs/new.md": "new\n"},
			want:    map[string]string{"docs/new.md": "new\n"},
			actions: map[string]Action{"docs/new.md": ActionAdded},
		},
		{
			name: "new upstream file the user already added differently conflicts",
			base: map[string]string{}, next: map[string]string{"new.md": "theirs\n"},
			edits: map[string]string{"new.md": "mine\n"},
			want: map[string]string{"new.md": "<<<<<<< current\nmine\n||||||| base app@1.0.0\n=======\ntheirs\n" +
				">>>>>>> next app@1.1.0\n"},
			actions: map[string]Action{"new.md": ActionConflict},
		},
		{
			name: "binary changed on both sides conflicts, keeping the user's",
			base: map[string]string{"logo.bin": "\x00base"}, next: map[string]string{"logo.bin": "\x00theirs"},
			edits:   map[string]string{"logo.bin": "\x00mine"},
			want:    map[string]string{"logo.bin": "\x00mine"},
			actions: map[string]Action{"logo.bin": ActionConflict},
		},
		{
			name: "binary changed upstream only", clean: true,
			base: map[string]string{"logo.bin": "\x00base"}, next: map[string]string{"logo.bin": "\x00theirs"},
			want:    map[string]string{"logo.bin": "\x00theirs"},
			actions: map[string]Action{"logo.bin": ActionModified},
		},
		{
			name: "files outside the template are untouched", clean: true,
			base: map[string]string{"a.txt": "a\n"}, next: map[string]string{},
			edits:   map[string]string{"mine.txt": "mine\n"},
			want:    map[string]string{"mine.txt": "mine\n"},
			actions: map[string]Action{"a.txt": ActionDeleted},
		},
		{
			name: "mode change upstream", clean: true,
			base: map[string]string{"run.sh": "echo\n"}, next: map[string]string{"run.sh 0755": "echo\n"},
			want:    map[string]string{"run.sh 0755": "echo\n"},
			actions: map[string]Action{"run.sh": ActionModified},
		},
		{
			name: "a directory where the template has a file conflicts",
			base: map[string]string{"a.txt": "a\n"}, next: map[string]string{"a.txt": "b\n"},
			edits:   map[string]string{"a.txt": del, "a.txt/inner": "mine\n"},
			want:    map[string]string{"a.txt/inner": "mine\n"},
			actions: map[string]Action{"a.txt": ActionConflict},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, next := updateTemplate("1.0.0", tt.base), updateTemplate("1.1.0", tt.next)
			dir := renderInto(t, base)
			for _, p := range slices.Sorted(maps.Keys(tt.edits)) {
				if tt.edits[p] == del {
					if err := os.Remove(filepath.Join(dir, p)); err != nil {
						t.Fatal(err)
					}
					continue
				}
				writeTestFile(t, dir, p, tt.edits[p], 0o644)
			}

			res, err := Update(context.Background(), base, next, updateInputs, dir)
			if err != nil {
				t.Fatalf("Update() error = %v", err)
			}
			if res.Clean != tt.clean {
				t.Errorf("Clean = %v, want %v (conflicts %v)", res.Clean, tt.clean, res.Conflicts())
			}
			got := map[string]Action{}
			for _, f := range res.Files {
				got[f.Path] = f.Action
				if f.Action == ActionConflict && f.Reason == "" {
					t.Errorf("%s: conflict without a reason", f.Path)
				}
			}
			for p, want := range tt.actions {
				if got[p] != want {
					t.Errorf("%s: action %q, want %q", p, got[p], want)
				}
			}
			tree := treeOf(t, dir)
			if tree["greeting.txt"] != "hello acme\n" {
				t.Errorf("greeting.txt = %q, want it rendered with the locked inputs", tree["greeting.txt"])
			}
			delete(tree, "greeting.txt")
			if !maps.Equal(tree, tt.want) {
				t.Errorf("tree after update:\n got %q\nwant %q", tree, tt.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "old")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("old/ should not exist after its only file is deleted (err %v)", err)
			}
		})
	}
}

func TestUpdateLock(t *testing.T) {
	tests := []struct {
		name          string
		edit          string
		wantConflicts []string
	}{
		{"clean update moves the lock", "", nil},
		{"conflicted update moves the lock and lists the conflicts", "mine\n", []string{"a.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := updateTemplate("1.0.0", map[string]string{"a.txt": "a\n"})
			next := updateTemplate("1.1.0", map[string]string{"a.txt": "theirs\n"})
			dir := renderInto(t, base)
			if tt.edit != "" {
				writeTestFile(t, dir, "a.txt", tt.edit, 0o644)
			}
			res, err := Update(context.Background(), base, next, updateInputs, dir)
			if err != nil {
				t.Fatal(err)
			}
			lock, err := ReadLock(dir)
			if err != nil {
				t.Fatal(err)
			}
			e, ok := lock.Entry("app")
			if !ok {
				t.Fatal("no lock entry for app")
			}
			if e.Version != "1.1.0" || e.Digest != res.Entry.Digest || !slices.Equal(e.Conflicts, tt.wantConflicts) {
				t.Errorf("lock entry = %+v, want version 1.1.0, next's digest and conflicts %v", e, tt.wantConflicts)
			}
		})
	}
}

func TestUpdateErrors(t *testing.T) {
	base := updateTemplate("1.0.0", map[string]string{"a.txt": "a\n"})
	other := updateTemplate("1.0.1", map[string]string{"a.txt": "other\n"})
	next := updateTemplate("1.1.0", map[string]string{"a.txt": "b\n"})
	renamed := mapSource(minimalManifest("renamed",
		"inputs: {type: object, additionalProperties: false, properties: {org: {type: string}}}"),
		map[string]string{"files/a.txt": "a\n"})
	tests := []struct {
		name       string
		base, next Source
		want       string
		wantIs     error
	}{
		{"base not the locked one", other, next, "does not match", ErrBaseMismatch},
		{"no base", nil, next, "needs the base", nil},
		{"different templates", renamed, next, "base template is renamed but next is app", nil},
		{"inputs invalid for next", base, mapSource(minimalManifest("app",
			"inputs: {type: object, additionalProperties: false, required: [region]}"), map[string]string{"files/a.txt": "a\n"}),
			"region: missing", ErrInvalidInputs},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := renderInto(t, base)
			before := treeOf(t, dir)
			_, err := Update(context.Background(), tt.base, tt.next, updateInputs, dir)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Update() error = %v, want it to contain %q", err, tt.want)
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("Update() error = %v, want errors.Is %v", err, tt.wantIs)
			}
			if after := treeOf(t, dir); !maps.Equal(before, after) {
				t.Errorf("a failed update changed the target: %q -> %q", before, after)
			}
		})
	}
}

func TestPlanDiff(t *testing.T) {
	base := updateTemplate("1.0.0", map[string]string{
		"keep.txt": "1\n2\n3\n4\n5\n6\n7\n8\n", "gone.txt": "gone\n", "run.sh": "echo\n", "c.txt": "a\nb\nc\n",
		"logo.bin": "\x00a",
	})
	next := updateTemplate("1.1.0", map[string]string{
		"keep.txt": "1\n2\n3\n4\n5\n6\n7\neight\n", "new.txt": "new\n", "run.sh 0755": "echo\n",
		"c.txt": "a\ntheirs\nc\n", "logo.bin": "\x00b",
	})
	tests := []struct {
		name   string
		base   Source
		golden string
	}{
		{"three-way", base, "plan-three-way.diff.golden"},
		{"two-way without a base", nil, "plan-two-way.diff.golden"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := renderInto(t, base)
			writeTestFile(t, dir, "keep.txt", "one\n2\n3\n4\n5\n6\n7\n8\n", 0o644)
			writeTestFile(t, dir, "c.txt", "a\nmine\nc\n", 0o644)
			before := treeOf(t, dir)
			res, err := Plan(context.Background(), tt.base, next, updateInputs, dir)
			if err != nil {
				t.Fatal(err)
			}
			if after := treeOf(t, dir); !maps.Equal(before, after) {
				t.Errorf("Plan() wrote to the target")
			}
			var b strings.Builder
			if err := res.WriteDiff(&b); err != nil {
				t.Fatal(err)
			}
			checkGolden(t, filepath.Join("testdata", tt.golden), b.String())
		})
	}
}
