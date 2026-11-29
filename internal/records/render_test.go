// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"path/filepath"
	"reflect"
	"testing"
)

// TestRenderGolden renders testdata/render/input.txtar's records and
// compares them with input.golden.txtar.
func TestRenderGolden(t *testing.T) {
	in := readArchive(t, filepath.Join("testdata", "render", "input.txtar"))
	out := make([]archiveFile, 0, len(in))
	for _, f := range in {
		rec, err := Parse(f.name, []byte(f.data))
		if err != nil {
			t.Fatalf("Parse(%s): %v", f.name, err)
		}
		got, err := Render(rec)
		if err != nil {
			t.Fatalf("Render(%s): %v", f.name, err)
		}
		out = append(out, archiveFile{name: f.name, data: string(got)})
	}
	checkGolden(t, filepath.Join("testdata", "render", "input.golden.txtar"), formatArchive(
		"The canonical Render of testdata/render/input.txtar.\n", out))
}

// TestRenderIdentity checks that Parse then Render is the identity on
// canonical files, and Render then Parse gives back the same record.
func TestRenderIdentity(t *testing.T) {
	for _, f := range readArchive(t, filepath.Join("testdata", "render", "input.golden.txtar")) {
		t.Run(f.name, func(t *testing.T) {
			rec, err := Parse(f.name, []byte(f.data))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got, err := Render(rec)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if string(got) != f.data {
				t.Errorf("Render(Parse(canonical)) changed the file:\n--- got ---\n%s\n--- want ---\n%s", got, f.data)
			}
			again, err := Parse(f.name, got)
			if err != nil {
				t.Fatalf("Parse(Render): %v", err)
			}
			if !sameRecord(rec, again) {
				t.Errorf("Parse(Render(r)) = %+v, want %+v", again, rec)
			}
		})
	}
}

// TestRenderFixtures checks that Render is stable on every valid record in
// the lint fixtures: rendering a rendered record changes nothing.
func TestRenderFixtures(t *testing.T) {
	fsys := archiveFS(t, readArchive(t, filepath.Join("testdata", "lint", "valid.txtar")))
	for name, f := range fsys {
		rec, err := Parse(name, f.Data)
		if err != nil {
			continue // not a record
		}
		once, err := Render(rec)
		if err != nil {
			t.Fatalf("Render(%s): %v", name, err)
		}
		rec2, err := Parse(name, once)
		if err != nil {
			t.Fatalf("Parse(Render(%s)): %v", name, err)
		}
		twice, err := Render(rec2)
		if err != nil {
			t.Fatalf("Render(Parse(Render(%s))): %v", name, err)
		}
		if string(once) != string(twice) {
			t.Errorf("%s: Render is not stable:\n%s\n---\n%s", name, once, twice)
		}
	}
}

func TestRenderNil(t *testing.T) {
	if _, err := Render((*Intent)(nil)); err == nil {
		t.Error("Render(nil) succeeded")
	}
}

// sameRecord compares two records, ignoring where they were parsed from.
func sameRecord(a, b Record) bool {
	return reflect.DeepEqual(withoutSource(a), withoutSource(b))
}

func withoutSource(r Record) Record {
	switch v := r.(type) {
	case *Intent:
		c := *v
		c.src = nil
		return &c
	case *Plan:
		c := *v
		c.src = nil
		return &c
	case *Interruption:
		c := *v
		c.src = nil
		return &c
	case *Gate:
		c := *v
		c.src = nil
		return &c
	case *Run:
		c := *v
		c.src = nil
		return &c
	case *Policy:
		c := *v
		c.src = nil
		return &c
	case *Deployment:
		c := *v
		c.src = nil
		return &c
	case *Evidence:
		c := *v
		c.src = nil
		return &c
	}
	return r
}
