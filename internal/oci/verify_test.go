// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
)

// releaseIdentity is the certificate identity of ktiro's release workflow.
const releaseIdentity = "https://github.com/bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/main"

// tree is a small template, version-stamped through a.txt.
func tree(a string) fstest.MapFS {
	return fstest.MapFS{
		"template.yaml": {Data: []byte("apiVersion: ktiro.bitwisemedia.uk/v1alpha1\nkind: Template\n" +
			"metadata: {name: app}\n" +
			"inputs: {type: object, additionalProperties: false, required: [org], properties: {org: {type: string}}}\n" +
			"render: [README.md]\n")},
		"files/README.md": {Data: []byte("# {{ .Org }}\n")},
		"files/a.txt":     {Data: []byte(a)},
		"files/run.sh":    {Data: []byte("#!/bin/sh\n"), Mode: 0o755},
	}
}

// repo is the template repository in a test registry.
func repo(t *testing.T, referrers bool) oci.Reference {
	t.Helper()
	ref, err := oci.ParseReference("oci://" + ocitest.Registry(t, referrers) + "/templates/app")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// tagged returns ref with tag.
func tagged(ref oci.Reference, tag string) oci.Reference {
	ref.Tag = tag
	return ref
}

func TestVerify(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	key := ocitest.NewKey(t)
	tests := []struct {
		name     string
		sign     ocitest.Signer // nil: unsigned
		other    bool           // sign a different artifact and attach its bundle: a tampered digest
		verifier oci.Verifier
		want     error
	}{
		{"keyless", signer, false, signer.Verifier(oci.DefaultIdentity()), nil},
		{"keyless with the exact identity", signer, false,
			signer.Verifier(oci.Identity{Subject: releaseIdentity, Issuer: oci.GitHubIssuer}), nil},
		{"another workflow", signer.As(
			"https://github.com/bitwise-media-group/ktiro/.github/workflows/ci.yaml@refs/heads/main",
			oci.GitHubIssuer), false, signer.Verifier(oci.DefaultIdentity()), oci.ErrUnverified},
		{"another branch", signer.As(
			"https://github.com/bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/evil",
			oci.GitHubIssuer), false, signer.Verifier(oci.DefaultIdentity()), oci.ErrUnverified},
		{"another issuer", signer.As(releaseIdentity, "https://accounts.google.com"), false,
			signer.Verifier(oci.DefaultIdentity()), oci.ErrUnverified},
		{"an untrusted CA", ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer), false,
			signer.Verifier(oci.DefaultIdentity()), oci.ErrUnverified},
		{"unsigned", nil, false, signer.Verifier(oci.DefaultIdentity()), oci.ErrNoSignature},
		{"a tampered digest", signer, true, signer.Verifier(oci.DefaultIdentity()), oci.ErrUnverified},
		{"a key", key, false, key.Verifier(), nil},
		{"another key", ocitest.NewKey(t), false, key.Verifier(), oci.ErrUnverified},
		{"a keyless signature against a key", signer, false, key.Verifier(), oci.ErrUnverified},
		{"a key signature against an identity", key, false, signer.Verifier(oci.DefaultIdentity()),
			oci.ErrUnverified},
	}
	for _, referrers := range []bool{true, false} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s/referrers=%v", tt.name, referrers), func(t *testing.T) {
				c := ocitest.Client()
				ref := repo(t, referrers)
				desc := ocitest.Publish(t, c, tagged(ref, "v1.0.0"), tree("a\n"), nil)
				switch {
				case tt.other:
					other := ocitest.Publish(t, c, tagged(ref, "v0.9.0"), tree("other\n"), nil)
					ocitest.Attach(t, c, ref, desc, tt.sign.Sign(t, other))
				case tt.sign != nil:
					ocitest.Attach(t, c, ref, desc, tt.sign.Sign(t, desc))
				}
				src := &oci.OCISource{Ref: ref.Source(), Tag: "v1.0.0", Verifier: tt.verifier, Client: c}
				_, sig, err := src.Verify(t.Context())
				if !errors.Is(err, tt.want) {
					t.Fatalf("Verify = %v, want %v", err, tt.want)
				}
				if err == nil && sig.Identity != releaseIdentity && sig.Identity != "key" {
					t.Errorf("signature identity = %q", sig.Identity)
				}
				if err != nil {
					// Nothing unverified is pulled.
					if _, _, err := src.Fetch(t.Context()); !errors.Is(err, tt.want) {
						t.Errorf("Fetch = %v, want %v", err, tt.want)
					}
				}
			})
		}
	}
}

func TestVerifyAnySignature(t *testing.T) {
	// One bad bundle beside a good one still verifies: a re-signed artifact
	// carries both.
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	desc := ocitest.Publish(t, c, tagged(ref, "v1.0.0"), tree("a\n"), signer.As("someone@example.com", oci.GitHubIssuer))
	ocitest.Attach(t, c, ref, desc, signer.Sign(t, desc))
	src := &oci.OCISource{Ref: ref.Source(), Digest: desc.Digest.String(),
		Verifier: signer.Verifier(oci.DefaultIdentity()), Client: c}
	if _, _, err := src.Verify(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestPullByDigest(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	desc := ocitest.Publish(t, c, tagged(ref, "v1.0.0"), tree("a\n"), signer)
	tests := []struct {
		name        string
		src         *oci.OCISource
		wantVersion string
	}{
		{"digest field", &oci.OCISource{Ref: ref.Source(), Digest: desc.Digest.String()}, ""},
		{"digest in the reference", &oci.OCISource{Ref: ref.WithDigest(desc.Digest.String()).String()}, ""},
		{"digest with a recorded version", &oci.OCISource{Ref: ref.Source(), Digest: desc.Digest.String(),
			Version: "1.0.0"}, "1.0.0"},
		{"tag and digest", &oci.OCISource{Ref: ref.Source(), Tag: "v1.0.0", Digest: desc.Digest.String()}, "1.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.src
			src.Verifier, src.Client = signer.Verifier(oci.DefaultIdentity()), c
			fsys, origin, err := src.Fetch(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if origin.Digest != desc.Digest.String() || origin.Source != ref.Source() || origin.Version != tt.wantVersion {
				t.Errorf("origin = %+v, want %s@%s version %q", origin, ref.Source(), desc.Digest, tt.wantVersion)
			}
			data, err := fs.ReadFile(fsys, "files/a.txt")
			if err != nil || string(data) != "a\n" {
				t.Errorf("files/a.txt = %q, %v", data, err)
			}
			if info, err := fs.Stat(fsys, "files/run.sh"); err != nil || info.Mode() != 0o755 {
				t.Errorf("files/run.sh mode = %v, %v; want 0755", info.Mode(), err)
			}
		})
	}
}

func TestPullErrors(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	desc := ocitest.Publish(t, c, tagged(ref, "v1.0.0"), tree("a\n"), signer)
	other := ocitest.Publish(t, c, tagged(ref, "v2.0.0"), tree("b\n"), signer)
	const missing = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	tests := []struct {
		name string
		src  *oci.OCISource
		want string
	}{
		{"nothing picked", &oci.OCISource{Ref: ref.Source()}, "pick the artifact"},
		{"a channel and a tag", &oci.OCISource{Ref: ref.Source(), Channel: oci.ChannelStable, Tag: "v1.0.0"},
			"a channel picks"},
		{"an unknown channel", &oci.OCISource{Ref: ref.Source(), Channel: "nightly"}, "unknown channel"},
		{"a tag on another digest", &oci.OCISource{Ref: ref.Source(), Tag: "v1.0.0", Digest: other.Digest.String()},
			"points at"},
		{"a missing digest", &oci.OCISource{Ref: ref.Source(), Digest: missing}, "not found"},
		{"no verifier", &oci.OCISource{Ref: ref.Source(), Digest: desc.Digest.String()}, "no verifier"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.src
			src.Client = c
			if tt.name != "no verifier" {
				src.Verifier = signer.Verifier(oci.DefaultIdentity())
			}
			if _, _, err := src.Fetch(t.Context()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Fetch = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestPullRefusesOtherArtifacts(t *testing.T) {
	// A signed image is not a template: only the Flux artifact format pulls.
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	p, err := oci.Pack(tree("a\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Manifest = []byte(strings.Replace(string(p.Manifest), oci.FluxConfigMediaType, ocispec.MediaTypeImageConfig, 1))
	p.Descriptor = ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Size: int64(len(p.Manifest)),
		Digest: digestOf(p.Manifest)}
	desc, err := c.Push(t.Context(), tagged(ref, "v1.0.0"), p)
	if err != nil {
		t.Fatal(err)
	}
	ocitest.Attach(t, c, ref, desc, signer.Sign(t, desc))
	src := &oci.OCISource{Ref: ref.Source(), Tag: "v1.0.0", Verifier: signer.Verifier(oci.DefaultIdentity()), Client: c}
	if _, _, err := src.Fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "not a Flux artifact") {
		t.Errorf("Fetch = %v, want a not-a-Flux-artifact error", err)
	}
}

func TestPushNeverMovesATag(t *testing.T) {
	c := ocitest.Client()
	ref := tagged(repo(t, true), "v1.0.0")
	ocitest.Publish(t, c, ref, tree("a\n"), nil)
	p, err := oci.Pack(tree("b\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Push(t.Context(), ref, p); err == nil || !strings.Contains(err.Error(), "tags never move") {
		t.Errorf("Push = %v, want a tags-never-move error", err)
	}
}

func TestLoadPublicKey(t *testing.T) {
	key := ocitest.NewKey(t)
	dir := t.TempDir()
	pemPath := filepath.Join(dir, "cosign.pub")
	if err := os.WriteFile(pemPath, key.PublicKeyPEM(t), 0o644); err != nil {
		t.Fatal(err)
	}
	notPEM := filepath.Join(dir, "junk")
	if err := os.WriteFile(notPEM, []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ref  string
		want string
	}{
		{pemPath, ""},
		{notPEM, "junk"},
		{filepath.Join(dir, "missing"), "no such file"},
		{"hashivault://k", "unsupported scheme"},
		{"awskms://", "want awskms:///<key>"},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			pub, err := oci.LoadPublicKey(t.Context(), tt.ref)
			if tt.want == "" {
				if err != nil || pub == nil {
					t.Fatalf("LoadPublicKey = %v, %v", pub, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("LoadPublicKey = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestIdentityRefusesAnySigner(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	desc := ocitest.Publish(t, c, tagged(ref, "v1.0.0"), tree("a\n"), signer)
	for _, id := range []oci.Identity{{Issuer: oci.GitHubIssuer}, {SubjectRegexp: ".*"}} {
		src := &oci.OCISource{Ref: ref.Source(), Digest: desc.Digest.String(), Verifier: signer.Verifier(id), Client: c}
		if _, _, err := src.Verify(t.Context()); err == nil {
			t.Errorf("Verify with identity %+v succeeded; an incomplete identity must match no one", id)
		}
	}
}

// digestOf is the sha256 digest of data.
func digestOf(data []byte) digest.Digest { return digest.FromBytes(data) }
