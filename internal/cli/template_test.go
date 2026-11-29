// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
	"github.com/bitwise-media-group/ktiro/internal/template"
)

// writeTree writes path -> content files under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// templateDir writes version of a small template, whose a.txt is given, into
// a new directory and returns it.
func templateDir(t *testing.T, version, a string) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"template.yaml": "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: app, version: " + version + "}\n" +
			"inputs: {type: object, additionalProperties: false, required: [org], properties: {org: {type: string}}}\n" +
			"render: [README.md]\n",
		"files/README.md": "# {{ .Org }}\n",
		"files/a.txt":     a,
	})
	return dir
}

// rendered renders the 1.0.0 template into a new directory and returns the
// template's and the target's directories.
func rendered(t *testing.T) (base, target string) {
	t.Helper()
	base = templateDir(t, "1.0.0", "a\nb\nc\n")
	target = t.TempDir()
	inputs := filepath.Join(t.TempDir(), "inputs.json")
	writeTree(t, filepath.Dir(inputs), map[string]string{"inputs.json": `{"org": "acme"}`})
	if _, err := execute(t, "template", "render", "--from-dir", base, "--inputs", inputs, "--out", target); err != nil {
		t.Fatalf("render: %v", err)
	}
	return base, target
}

// readFile returns a file's content, or "" when it is absent.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func TestTemplateErrors(t *testing.T) {
	base, target := rendered(t)
	next := templateDir(t, "1.1.0", "a\nb\nC\n")
	badInputs := filepath.Join(t.TempDir(), "inputs.yaml")
	writeTree(t, filepath.Dir(badInputs), map[string]string{"inputs.yaml": "org: 3\n"})
	tests := []struct {
		name  string
		args  []string
		usage bool
		want  string
	}{
		{"render needs --from-dir", []string{"template", "render", "--out", target}, true, "--from-dir"},
		{"render needs --out", []string{"template", "render", "--from-dir", base}, true, "--out"},
		{"render takes no arguments", []string{"template", "render", "x"}, true, "unknown command"},
		{
			"render validates inputs",
			[]string{"template", "render", "--from-dir", base, "--inputs", badInputs, "--out", t.TempDir()},
			false, "inputs do not match",
		},
		{"diff needs --from-dir", []string{"template", "diff", target}, true, "--from-dir"},
		{"diff needs a locked target", []string{"template", "diff", "--from-dir", next, t.TempDir()}, false,
			"render it first"},
		{"update of a directory render needs a source", []string{"template", "update", target}, false,
			"--from-dir <next> --base-dir <base>"},
		{"update needs --base-dir", []string{"template", "update", "--from-dir", next, target}, true, "--base-dir"},
		{
			"update refuses a base that is not the locked one",
			[]string{"template", "update", "--from-dir", next, "--base-dir", next, target}, false,
			template.ErrBaseMismatch.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := execute(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
			if isUsage(err) != tt.usage {
				t.Errorf("isUsage(%v) = %v, want %v", err, isUsage(err), tt.usage)
			}
		})
	}
}

// writeInputs writes an inputs document and returns its path.
func writeInputs(t *testing.T, doc string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "inputs.yaml")
	writeTree(t, filepath.Dir(p), map[string]string{"inputs.yaml": doc})
	return p
}

// valueMetricDir is version 1.1.0 of the templateDir template, adding a
// required valueMetric input that policy.md renders.
func valueMetricDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"template.yaml": "apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: app, version: 1.1.0}\n" +
			"inputs: {type: object, additionalProperties: false, required: [org, valueMetric], " +
			"properties: {org: {type: string}, valueMetric: {type: string}}}\n" +
			"render: [README.md, policy.md]\n",
		"files/README.md": "# {{ .Org }}\n",
		"files/policy.md": "value metric: {{ .ValueMetric }}\n",
		"files/a.txt":     "a\nb\nc\n",
	})
	return dir
}

// appTree is the template the OCI tests publish; its tag gives its version.
func appTree(a string) fstest.MapFS {
	return fstest.MapFS{
		"template.yaml": {Data: []byte("apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: app}\n" +
			"inputs: {type: object, additionalProperties: false, required: [org], properties: {org: {type: string}}}\n" +
			"render: [README.md]\n")},
		"files/README.md": {Data: []byte("# {{ .Org }}\n")},
		"files/a.txt":     {Data: []byte(a)},
	}
}

// Tags the OCI tests publish under.
const (
	edgeOne = "1.0.0-edge.20261101000000.g1111111"
	edgeTwo = "1.1.0-edge.20261102000000.g2222222"
)

// ociRegistry is a registry with app's v1.0.0 (promoted from its edge
// build) and a newer edge build, key-signed, plus an unsigned artifact tagged "unsigned". It
// returns the repository, the flags that reach and trust it, and the
// artifacts' digests by tag.
func ociRegistry(t *testing.T) (oci.Reference, []string, map[string]string) {
	t.Helper()
	key := ocitest.NewKey(t)
	pub := filepath.Join(t.TempDir(), "cosign.pub")
	writeTree(t, filepath.Dir(pub), map[string]string{"cosign.pub": string(key.PublicKeyPEM(t))})
	ref, err := oci.ParseReference("oci://" + ocitest.Registry(t, true) + "/templates/app")
	if err != nil {
		t.Fatal(err)
	}
	c := ocitest.Client()
	tag := func(tag string) oci.Reference { r := ref; r.Tag = tag; return r }
	digests := map[string]string{}
	digests[edgeOne] = ocitest.Publish(t, c, tag(edgeOne), appTree("a\nb\nc\n"), key).Digest.String()
	digests["v1.0.0"] = ocitest.Tag(t, c, ref, appTree("a\nb\nc\n"), "v1.0.0").Digest.String()
	digests[edgeTwo] = ocitest.Publish(t, c, tag(edgeTwo), appTree("a\nb\nC\n"), key).Digest.String()
	digests["unsigned"] = ocitest.Publish(t, c, tag("unsigned"), appTree("unsigned\n"), nil).Digest.String()
	return ref, []string{"--plain-http", "--key", pub}, digests
}

func TestOCIFlagsIdentity(t *testing.T) {
	tests := []struct {
		name  string
		flags ociFlags
		want  oci.Identity
	}{
		{"defaults", ociFlags{}, oci.DefaultIdentity()},
		{"an exact identity keeps GitHub's issuer", ociFlags{identity: "https://x"},
			oci.Identity{Subject: "https://x", Issuer: oci.GitHubIssuer}},
		{"both regexps", ociFlags{identityRegexp: "^a$", issuerRegexp: "^b$"},
			oci.Identity{SubjectRegexp: "^a$", IssuerRegexp: "^b$"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.flags.identityFromFlags(); got != tt.want {
				t.Errorf("identity = %+v, want %+v", got, tt.want)
			}
		})
	}
}
