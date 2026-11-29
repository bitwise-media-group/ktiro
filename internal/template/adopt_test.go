// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// adoptTemplate is a baseline-only template, as toolchain is.
func adoptTemplate() FSSource {
	return mapSource(minimalManifest("toolchain",
		"baseline: {git: 'https://github.com/bitwise-media-group/toolchain', ref: v1, exclude: ['security/**']}",
		"rewrites: [{from: bitwise-media-group, to: '{{ .Org }}'}]",
		"inputs: {type: object, additionalProperties: false, properties: {org: {type: string}}}"),
		map[string]string{
			"baseline/README.md":        "bitwise-media-group toolchain\n",
			"baseline/bin/lint 0755":    "#!/bin/sh\n",
			"baseline/security/a.md":    "triage\n",
			"baseline/docs/overview.md": "docs\n",
		})
}

// upstreamRepo writes the repository the template's baseline is, plus files
// the template does not produce.
func upstreamRepo(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"README.md":        "bitwise-media-group toolchain\n",
		"bin/lint":         "#!/bin/sh\n",
		"security/a.md":    "triage, excluded so ignored\n",
		"docs/overview.md": "docs\n",
		"CHANGELOG.md":     "not rendered, so ignored\n",
	}
	maps.Copy(files, extra)
	for p, d := range files {
		writeTestFile(t, dir, p, d, 0o644)
	}
	return dir
}

func TestAdopt(t *testing.T) {
	in := Inputs{"org": "bitwise-media-group"}
	dir := upstreamRepo(t, nil)
	a, err := CheckAdoption(context.Background(), adoptTemplate(), in, dir)
	if err != nil || a.Err() != nil || a.Files != 3 {
		t.Fatalf("CheckAdoption = %+v, %v (%v); want 3 matching paths", a, err, a.Err())
	}
	if _, err := os.Stat(filepath.Join(dir, ".ktiro")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("CheckAdoption wrote %s", LockPath)
	}
	if _, err := Adopt(context.Background(), adoptTemplate(), in, dir); err != nil {
		t.Fatal(err)
	}
	lock, err := ReadLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := lock.Entry("toolchain")
	if !ok || !e.Adopted || e.Inputs["org"] != "bitwise-media-group" || e.Channel != "" || e.Trust != nil {
		t.Fatalf("lock entry = %+v, want an adopted dir entry", e)
	}

	// An adopted entry is never updated, nor planned.
	for name, run := range map[string]func() error{
		"Update": func() error {
			_, err := Update(context.Background(), adoptTemplate(), adoptTemplate(), in, dir)
			return err
		},
		"Plan": func() error {
			_, err := Plan(context.Background(), nil, adoptTemplate(), in, dir)
			return err
		},
	} {
		err := run()
		if ae, ok := errors.AsType[*AdoptedError](err); !ok || ae.Name != "toolchain" ||
			err.Error() != "toolchain is adopted: this repository is the template's baseline" {
			t.Errorf("%s of an adopted entry = %v, want an AdoptedError", name, err)
		}
	}
}

func TestAdoptMismatch(t *testing.T) {
	in := Inputs{"org": "bitwise-media-group"}
	dir := upstreamRepo(t, map[string]string{"docs/overview.md": "edited\n"})
	if err := os.Remove(filepath.Join(dir, "bin", "lint")); err != nil {
		t.Fatal(err)
	}
	a, err := Adopt(context.Background(), adoptTemplate(), in, dir)
	if !errors.Is(err, ErrNotAdoptable) {
		t.Fatalf("Adopt = %v, want ErrNotAdoptable", err)
	}
	want := []Mismatch{{"bin/lint", "missing"}, {"docs/overview.md", "content differs"}}
	if len(a.Mismatches) != len(want) || a.Mismatches[0] != want[0] || a.Mismatches[1] != want[1] {
		t.Errorf("mismatches = %v, want %v", a.Mismatches, want)
	}
	for _, p := range []string{"bin/lint (missing)", "docs/overview.md (content differs)", "2 of 3"} {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not name %q", err, p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".ktiro")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused adoption wrote %s", LockPath)
	}
	// Inputs that rewrite the baseline do not match the upstream repository.
	a, err = CheckAdoption(context.Background(), adoptTemplate(), Inputs{"org": "acme"}, upstreamRepo(t, nil))
	if err != nil || len(a.Mismatches) != 1 || a.Mismatches[0].Path != "README.md" {
		t.Errorf("CheckAdoption for another org = %+v, %v; want README.md to differ", a, err)
	}
}

func TestLockTrustChannelAdopted(t *testing.T) {
	const head = "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: TemplateLock\ntemplates:\n"
	const tail = "    inputs: {}\n" +
		"    inputsHash: sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a\n"
	entry := func(source, extra string) string {
		return head + "  - name: a\n    version: 1.0.0\n    digest: sha256:" + strings.Repeat("ab", 32) + "\n" +
			"    source: " + source + "\n" + extra + tail
	}
	const oci = "oci://registry.example/templates/a"
	keyless := "    trust: {identity: https://x, issuer: https://y}\n"
	tests := []struct {
		name, doc, want string
	}{
		{"keyless trust and a channel", entry(oci, "    channel: stable\n"+keyless), ""},
		{"regexp trust", entry(oci, "    trust: {identityRegexp: '^https://x$', issuerRegexp: '^https://y$'}\n"), ""},
		{"key trust", entry(oci, "    trust: {key: 'gcpkms://projects/p/locations/l/keyRings/r/cryptoKeys/k'}\n"),
			""},
		{"a PEM key path", entry(oci, "    trust: {key: cosign.pub}\n"), ""},
		{"adopted", entry("dir:templates/a", "    adopted: true\n"), ""},
		{"an unknown channel", entry(oci, "    channel: nightly\n"+keyless), "/channel"},
		{"a dir: entry with a channel", entry("dir:x", "    channel: edge\n"), "/channel"},
		{"a dir: entry with trust", entry("dir:x", keyless), "/trust"},
		{"keyless and key at once", entry(oci, "    trust: {identity: https://x, issuer: https://y, key: k}\n"),
			"/trust"},
		{"an identity and its regexp", entry(oci, "    trust: {identity: a, identityRegexp: b, issuer: c}\n"),
			"/trust"},
		{"no issuer", entry(oci, "    trust: {identity: a}\n"), "/trust"},
		{"an unsupported key scheme", entry(oci, "    trust: {key: 'hashivault://k'}\n"), "/trust"},
		{"adopted false", entry(oci, "    adopted: false\n"), "/adopted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, err := ParseLock([]byte(tt.doc))
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				out, err := l.Marshal()
				if err != nil {
					t.Fatal(err)
				}
				again, err := ParseLock(out)
				if err != nil {
					t.Fatalf("a marshalled lock does not parse: %v\n%s", err, out)
				}
				if a, b := l.Templates[0], again.Templates[0]; a.Channel != b.Channel || a.Adopted != b.Adopted ||
					(a.Trust == nil) != (b.Trust == nil) || (a.Trust != nil && *a.Trust != *b.Trust) {
					t.Errorf("round trip changed the entry: %+v to %+v", a, b)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ParseLock = %v, want an error at %q", err, tt.want)
			}
		})
	}
}

func TestRenderRecordsOriginChannelAndTrust(t *testing.T) {
	src := mapSource(minimalManifest("t"), map[string]string{"files/a": "a"})
	src.Origin = Origin{Source: "oci://registry.example/templates/t", Channel: "edge",
		Trust: &Trust{Key: "cosign.pub"}}
	r, err := Render(context.Background(), src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Entry.Channel != "edge" || r.Entry.Trust == nil || r.Entry.Trust.Key != "cosign.pub" {
		t.Errorf("entry = %+v, want the origin's channel and trust", r.Entry)
	}
	for trust, want := range map[Trust]string{
		{Key: "cosign.pub"}:                             "key cosign.pub",
		{Identity: "https://x", Issuer: "https://y"}:    "identity https://x (issuer https://y)",
		{IdentityRegexp: "^x$", IssuerRegexp: "^y$"}:    "identity ~^x$ (issuer ~^y$)",
		{Identity: "https://x", IssuerRegexp: "^https"}: "identity https://x (issuer ~^https)",
	} {
		if got := trust.String(); got != want {
			t.Errorf("%+v.String() = %q, want %q", trust, got, want)
		}
	}
}
