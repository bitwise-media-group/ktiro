// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
	"github.com/bitwise-media-group/ktiro/internal/template"
)

// Edge builds and releases as patchy publishes them.
const (
	edge100 = "1.0.0-edge.20261101000000.g1111111"
	edge110 = "1.1.0-edge.20261102000000.g2222222"
	edge109 = "1.0.9-edge.20261231000000.g3333333" // newer timestamp, older version
)

// published is a registry holding v1.0.0 (promoted from its edge build) and
// a newer edge build, both signed, plus a sha tag and an older-version edge
// build with a later timestamp.
func published(t *testing.T) (*oci.Client, oci.Reference, *ocitest.Keyless) {
	t.Helper()
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	ocitest.Publish(t, c, tagged(ref, edge100), tree("a\nb\nc\n"), signer)
	ocitest.Tag(t, c, ref, tree("a\nb\nc\n"), "sha-1111111111111111111111111111111111111111")
	ocitest.Tag(t, c, ref, tree("a\nb\nc\n"), "v1.0.0")
	ocitest.Publish(t, c, tagged(ref, edge109), tree("a\nb\nold\n"), signer)
	ocitest.Publish(t, c, tagged(ref, edge110), tree("a\nb\nC\n"), signer)
	return c, ref, signer
}

func TestOCISourceChannels(t *testing.T) {
	c, ref, signer := published(t)
	tests := []struct {
		channel     oci.Channel
		wantTag     string
		wantVersion string
	}{
		{oci.ChannelStable, "v1.0.0", "1.0.0"},
		{oci.ChannelEdge, edge110, edge110},
	}
	for _, tt := range tests {
		t.Run(string(tt.channel), func(t *testing.T) {
			src := &oci.OCISource{Ref: ref.Source(), Channel: tt.channel, Verifier: signer.Verifier(oci.DefaultIdentity()),
				Client: c}
			r, err := src.Resolve(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if r.Ref.Tag != tt.wantTag || r.Version != tt.wantVersion {
				t.Errorf("resolved %s version %s, want %s version %s", r.Ref.Tag, r.Version, tt.wantTag, tt.wantVersion)
			}
		})
	}
}

func TestOCISourceRenderAndUpdate(t *testing.T) {
	c, ref, signer := published(t)
	verifier := signer.Verifier(oci.DefaultIdentity())
	in := template.Inputs{"org": "acme"}

	// Onboarding: render stable.
	stable := &oci.OCISource{Ref: ref.Source(), Channel: oci.ChannelStable, Verifier: verifier, Client: c}
	r, err := template.Render(t.Context(), stable, in)
	if err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := r.Write(target); err != nil {
		t.Fatal(err)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := lock.Entry("app")
	resolved, _ := stable.Resolve(t.Context())
	if e.Source != ref.Source() || e.Digest != resolved.Descriptor.Digest.String() || e.Version != "1.0.0" {
		t.Fatalf("lock entry = %+v, want %s@%s version 1.0.0", e, ref.Source(), resolved.Descriptor.Digest)
	}

	// A local change, then an update to edge: base comes back from the
	// lock's source and digest alone.
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("mine\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := &oci.OCISource{Ref: e.Source, Digest: e.Digest, Version: e.Version, Verifier: verifier, Client: c}
	next := &oci.OCISource{Ref: ref.Source(), Channel: oci.ChannelEdge, Verifier: verifier, Client: c}
	res, err := template.Update(t.Context(), base, next, e.Inputs, target)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Clean {
		t.Fatalf("update conflicted: %v", res.Conflicts())
	}
	data, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(data) != "mine\nb\nC\n" {
		t.Errorf("a.txt = %q, %v; want the local edit and the upstream change", data, err)
	}
	lock, err = template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	e, _ = lock.Entry("app")
	nr, _ := next.Resolve(t.Context())
	if e.Version != edge110 || e.Digest != nr.Descriptor.Digest.String() || e.Source != ref.Source() {
		t.Errorf("lock entry = %+v, want %s@%s", e, edge110, nr.Descriptor.Digest)
	}

	// The lock now names the edge build: the stable artifact is no longer
	// a valid base.
	stale := &oci.OCISource{Ref: ref.Source(), Tag: "v1.0.0", Verifier: verifier, Client: c}
	if _, err := template.Update(t.Context(), stale, next, e.Inputs, target); !errors.Is(err,
		template.ErrBaseMismatch) {
		t.Errorf("update from a stale base = %v, want ErrBaseMismatch", err)
	}
}
