// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNextID(t *testing.T) {
	dir := func() *fstest.MapFile { return &fstest.MapFile{Mode: 0o755 | 1<<31} }
	tests := []struct {
		name string
		fsys fstest.MapFS
		want string
	}{
		{"no intents directory", fstest.MapFS{}, "0001"},
		{"empty intents directory", fstest.MapFS{"intents": dir()}, "0001"},
		{"one intent", fstest.MapFS{"intents/0001-a/intent.md": {}}, "0002"},
		{"gaps are never filled", fstest.MapFS{"intents/0001-a/intent.md": {}, "intents/0007-b/intent.md": {}}, "0008"},
		{"legacy three-digit id", fstest.MapFS{"intents/016-old/intent.md": {}}, "0017"},
		{"past four digits", fstest.MapFS{"intents/9999-a/intent.md": {}}, "10000"},
		{"files and odd names are ignored", fstest.MapFS{
			"intents/0042-notes.md": {}, "intents/README.md": {}, "intents/drafts/x.md": {}, "intents/0003-a/intent.md": {},
		}, "0004"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NextID(tt.fsys)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("NextID() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestSlugify(t *testing.T) {
	tests := []struct{ title, want string }{
		{"Export a year of invoices as one ZIP", "export-a-year-of-invoices-as-one-zip"},
		{"  Fix: the --flag's   parser!  ", "fix-the-flags-parser"},
		{"Port patchy\u2019s changeset push", "port-patchys-changeset-push"},
		{"Café crème", "caf-cr-me"},
		{"日本語", ""},
		{"M5: Port src/priority.ts", "m5-port-src-priority-ts"},
		{strings.Repeat("word ", 20), strings.TrimSuffix(strings.Repeat("word-", 12), "-")},
		{strings.Repeat("x", 70), strings.Repeat("x", 60)},
	}
	for _, tt := range tests {
		got := Slugify(tt.title)
		if got != tt.want {
			t.Errorf("Slugify(%q) = %q, want %q", tt.title, got, tt.want)
		}
		if len(got) > MaxSlugLen {
			t.Errorf("Slugify(%q) is %d long", tt.title, len(got))
		}
	}
}

func TestScaffold(t *testing.T) {
	in, data, err := Scaffold(NewIntent{
		ID: "0003", Title: "Export a year of invoices", Product: "ktiro",
		Author: "sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ", Repositories: []string{"bitwise-media-group/ktiro"},
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Intent
id: "0003"
slug: export-a-year-of-invoices
title: Export a year of invoices
product: ktiro
author: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ
repositories:
  - bitwise-media-group/ktiro
---

# Export a year of invoices

## Request
`
	if string(data) != want {
		t.Errorf("Scaffold() =\n%s\nwant\n%s", data, want)
	}
	if in.Slug != "export-a-year-of-invoices" {
		t.Errorf("Slug = %s", in.Slug)
	}

	// The stub passes lint: an empty Request is a warning, not an error.
	fsys := fstest.MapFS{"intents/0003-export-a-year-of-invoices/intent.md": {Data: data}}
	ds, err := Lint(fsys, LintOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if ds.HasErrors() || !slices.ContainsFunc(ds, func(d Diagnostic) bool { return d.Message == "## Request is empty" }) {
		t.Errorf("Lint(stub) = %v, want no errors and the empty-Request warning", ds)
	}
}

func TestScaffoldErrors(t *testing.T) {
	base := NewIntent{ID: "0001", Title: "T", Product: "ktiro", Author: "sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ"}
	tests := []struct {
		name   string
		modify func(*NewIntent)
		want   string
	}{
		{"no slug derivable", func(n *NewIntent) { n.Title = "日本語" }, "cannot derive a slug"},
		{"bad slug", func(n *NewIntent) { n.Slug = "Not_Kebab" }, "slug:"},
		{"bad product", func(n *NewIntent) { n.Product = "Bad Product" }, "product:"},
		{"bad author", func(n *NewIntent) { n.Author = "alice@example.com" }, "author:"},
		{"bad repo", func(n *NewIntent) { n.Repositories = []string{"not-a-repo"} }, "repositories[0]:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := base
			tt.modify(&n)
			if _, _, err := Scaffold(n); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Scaffold() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
