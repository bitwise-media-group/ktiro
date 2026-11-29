// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"reflect"
	"strings"
	"testing"
)

// testEntry returns a valid lock entry for name with inputs in.
func testEntry(t *testing.T, name string, in Inputs) LockEntry {
	t.Helper()
	hash, err := in.Hash()
	if err != nil {
		t.Fatal(err)
	}
	return LockEntry{
		Name: name, Version: "1.0.0", Source: "dir:templates/" + name, Inputs: in, InputsHash: hash,
		Digest: "sha256:" + strings.Repeat("ab", 32),
	}
}

func TestLockRoundTrip(t *testing.T) {
	l := NewLock()
	l.Set(testEntry(t, "workflows", Inputs{"tenant": map[string]any{"org": "acme"}, "n": int64(2), "f": 1.5}))
	l.Set(testEntry(t, "toolchain", Inputs{}))
	conflicted := testEntry(t, "agents", Inputs{"list": []any{"a", true, nil}})
	conflicted.Conflicts = []string{"a.txt"}
	l.Set(conflicted)

	data, err := l.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseLock(data)
	if err != nil {
		t.Fatalf("ParseLock() error = %v\n%s", err, data)
	}
	if !reflect.DeepEqual(got, l) {
		t.Errorf("round trip changed the lock:\n got %#v\nwant %#v", got, l)
	}
	names := []string{got.Templates[0].Name, got.Templates[1].Name, got.Templates[2].Name}
	if strings.Join(names, ",") != "agents,toolchain,workflows" {
		t.Errorf("entries = %v, want them sorted by name", names)
	}
	again, err := got.Marshal()
	if err != nil || string(again) != string(data) {
		t.Errorf("Marshal() is not stable:\n%s\n%s", data, again)
	}

	// Set replaces an entry with the same name.
	e := testEntry(t, "toolchain", Inputs{})
	e.Version = "2.0.0"
	got.Set(e)
	if e2, ok := got.Entry("toolchain"); !ok || e2.Version != "2.0.0" || len(got.Templates) != 3 {
		t.Errorf("Set() did not replace the entry: %+v", got.Templates)
	}
}

func TestParseLockErrors(t *testing.T) {
	const head = "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: TemplateLock\n"
	digest := "sha256:" + strings.Repeat("ab", 32)
	// The inputsHash of {}.
	const emptyHash = "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	entry := func(name, hash string) string {
		return "  - {name: " + name + ", version: 1.0.0, digest: '" + digest + "', source: dir:x, inputs: {}, " +
			"inputsHash: '" + hash + "'}\n"
	}
	tests := []struct {
		name, data, want string
	}{
		{"valid", head + "templates:\n" + entry("a", emptyHash), ""},
		{"wrong kind", "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\ntemplates: []\n", "/kind"},
		{"missing digest", head + "templates:\n  - {name: a, version: 1.0.0, source: x, inputs: {}, " +
			"inputsHash: '" + emptyHash + "'}\n", "digest"},
		{"inputs edited by hand", head + "templates:\n" + entry("a", "sha256:"+strings.Repeat("00", 32)),
			"does not match its inputs"},
		{"locked twice", head + "templates:\n" + entry("a", emptyHash) + entry("a", emptyHash), "locked twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseLock([]byte(tt.data))
			if tt.want == "" {
				if err != nil {
					t.Fatalf("ParseLock() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseLock() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestReadLockMissing(t *testing.T) {
	l, err := ReadLock(t.TempDir())
	if err != nil || len(l.Templates) != 0 || l.Kind != KindTemplateLock {
		t.Errorf("ReadLock(empty dir) = %+v, %v; want an empty lock", l, err)
	}
}
