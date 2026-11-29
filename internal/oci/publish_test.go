// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitwise-media-group/ktiro/internal/oci"
	"github.com/bitwise-media-group/ktiro/internal/oci/ocitest"
)

const (
	commit  = "70d3589aaaabbbbccccddddeeeeffff000011112"
	commit2 = "1234567aaaabbbbccccddddeeeeffff000011112"
)

// commitTime is the build's commit time; the edge tag carries it in UTC.
var commitTime = time.Date(2026, 11, 9, 15, 30, 12, 0, time.FixedZone("CET", 3600))

// sourceDir writes tree (a template without a baseline) into a directory.
func sourceDir(t *testing.T, a string) string {
	t.Helper()
	dir := t.TempDir()
	for name, f := range tree(a) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(p, f.Data, mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// edgeOptions is an edge build of a at commit.
func edgeOptions(t *testing.T, a, revision string) oci.EdgeOptions {
	return oci.EdgeOptions{Dir: sourceDir(t, a), Version: "1.2.3", Revision: revision, Time: commitTime,
		Source: "https://github.com/bitwise-media-group/ktiro"}
}

func TestEdgeTag(t *testing.T) {
	tests := []struct {
		version, revision, want string
		wantErr                 bool
	}{
		{"1.2.3", commit, "1.2.3-edge.20261109143012.g70d3589", false},
		{"1.2.3", "70d3589", "1.2.3-edge.20261109143012.g70d3589", false},
		{"v1.2.3", commit, "", true},
		{"1.2", commit, "", true},
		{"1.2.3", "main", "", true},
	}
	for _, tt := range tests {
		got, err := oci.EdgeTag(tt.version, commitTime, tt.revision)
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("EdgeTag(%q, %q) = %q, %v; want %q", tt.version, tt.revision, got, err, tt.want)
		}
		if err == nil && !oci.ChannelEdge.Matches(got) {
			t.Errorf("EdgeTag %q is not on the edge channel", got)
		}
	}
}

func TestPublishEdge(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	key := ocitest.NewKey(t)
	tests := []struct {
		name     string
		signer   oci.Signer
		verifier oci.Verifier
		wantID   string
	}{
		{"keyless", signer.Signer(), signer.Verifier(oci.DefaultIdentity()), releaseIdentity},
		{"key", key.Signer(), key.Verifier(), "key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := ocitest.Client()
			ref := repo(t, true)
			p := &oci.Publisher{Client: c, Signer: tt.signer, Verifier: tt.verifier}
			res, err := p.Edge(t.Context(), ref, edgeOptions(t, "a\n", commit))
			if err != nil {
				t.Fatal(err)
			}
			const tag = "1.2.3-edge.20261109143012.g70d3589"
			if !res.Signed || res.Signature == nil || res.Signature.Identity != tt.wantID ||
				len(res.Tags) != 1 || res.Tags[0] != (oci.TagRecord{Tag: tag, Action: oci.ActionPushed, Digest: res.Digest}) {
				t.Fatalf("result = %+v", res)
			}
			// The artifact pulls and verifies through the consumer side, and
			// carries patchy's annotations.
			src := &oci.OCISource{Ref: ref.Source(), Tag: tag, Verifier: tt.verifier, Client: c}
			r, a, err := src.Pull(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if r.Descriptor.Digest.String() != res.Digest {
				t.Errorf("pulled %s, published %s", r.Descriptor.Digest, res.Digest)
			}
			if a.Manifest.Annotations[oci.RevisionAnnotation] != "main@sha1:"+commit ||
				a.Manifest.Annotations[oci.SourceAnnotation] != "https://github.com/bitwise-media-group/ktiro" {
				t.Errorf("annotations = %v", a.Manifest.Annotations)
			}

			// A re-run is idempotent: the same digest under the tag, already
			// signed, so nothing is pushed or signed.
			again, err := p.Edge(t.Context(), ref, edgeOptions(t, "a\n", commit))
			if err != nil {
				t.Fatal(err)
			}
			if again.Signed || again.Digest != res.Digest || again.Tags[0].Action != oci.ActionSkippedCurrent {
				t.Errorf("re-run = %+v, want skipped-current and unsigned", again)
			}
			bundles, err := c.Bundles(t.Context(), ref, r.Descriptor)
			if err != nil || len(bundles) != 1 {
				t.Errorf("bundles = %d, %v; want exactly the first run's", len(bundles), err)
			}
		})
	}
}

func TestPublishEdgeEdgeCases(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	p := &oci.Publisher{Client: c, Signer: signer.Signer(), Verifier: signer.Verifier(oci.DefaultIdentity())}

	t.Run("dry run pushes nothing", func(t *testing.T) {
		res, err := p.Edge(t.Context(), ref, func() oci.EdgeOptions {
			o := edgeOptions(t, "a\n", commit)
			o.DryRun = true
			return o
		}())
		if err != nil || !res.DryRun || res.Tags[0].Action != oci.ActionWouldPush || res.Digest == "" {
			t.Fatalf("dry run = %+v, %v", res, err)
		}
		if tags, err := c.Tags(t.Context(), ref); err == nil && len(tags) > 0 {
			t.Errorf("dry run pushed %v", tags)
		}
	})

	t.Run("an edge tag on another digest is left alone", func(t *testing.T) {
		if _, err := p.Edge(t.Context(), ref, edgeOptions(t, "a\n", commit)); err != nil {
			t.Fatal(err)
		}
		res, err := p.Edge(t.Context(), ref, edgeOptions(t, "changed\n", commit))
		if err != nil || res.Signed || res.Tags[0].Action != oci.ActionSkippedTagExists {
			t.Errorf("result = %+v, %v; want skipped-tag-exists", res, err)
		}
	})

	t.Run("a signature the verifier rejects fails", func(t *testing.T) {
		wrong := &oci.Publisher{Client: c, Verifier: p.Verifier,
			Signer: signer.As("https://github.com/someone/else/.github/workflows/x.yaml@refs/heads/main",
				oci.GitHubIssuer).Signer()}
		_, err := wrong.Edge(t.Context(), ref, edgeOptions(t, "other\n", commit2))
		if !errors.Is(err, oci.ErrUnverified) || !strings.Contains(err.Error(), "new signature does not verify") {
			t.Errorf("Edge = %v, want the new signature refused", err)
		}
	})

	t.Run("no signer", func(t *testing.T) {
		bare := &oci.Publisher{Client: c}
		if _, err := bare.Edge(t.Context(), ref, edgeOptions(t, "x\n", commit2)); err == nil {
			t.Error("Edge without a signer succeeded")
		}
	})
}

func TestPromote(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	verifier := signer.Verifier(oci.DefaultIdentity())
	tests := []struct {
		name    string
		setup   func(t *testing.T, c *oci.Client, ref oci.Reference) // beyond the signed 1.2.3 edge build of commit
		opts    oci.PromoteOptions
		want    string // the promoted digest's content; empty expects an error
		wantErr string
	}{
		{"the newest edge build", func(t *testing.T, c *oci.Client, ref oci.Reference) {
			ocitest.Publish(t, c, tagged(ref, "1.2.3-edge.20261101000000.g0000000"), tree("older\n"), signer)
			ocitest.Publish(t, c, tagged(ref, "1.3.0-edge.20261201000000.g0000000"), tree("later version\n"), signer)
		}, oci.PromoteOptions{Version: "1.2.3", Revision: commit}, "a\n", ""},
		{"a re-promote is a no-op", func(t *testing.T, c *oci.Client, ref oci.Reference) {
			p := &oci.Publisher{Client: c, Verifier: verifier}
			if _, err := p.Promote(t.Context(), ref, oci.PromoteOptions{Version: "1.2.3"}); err != nil {
				t.Fatal(err)
			}
		}, oci.PromoteOptions{Version: "1.2.3"}, "a\n", ""},
		{"a release tag on another digest", func(t *testing.T, c *oci.Client, ref oci.Reference) {
			ocitest.Publish(t, c, tagged(ref, "v1.2.3"), tree("hand-pushed\n"), signer)
		}, oci.PromoteOptions{Version: "1.2.3"}, "", "tags never move"},
		{"another commit's build", nil, oci.PromoteOptions{Version: "1.2.3", Revision: commit2}, "",
			"was built from"},
		{"no build of the version", nil, oci.PromoteOptions{Version: "2.0.0"}, "", "no 2.0.0-edge.* build"},
		{"an unsigned build", func(t *testing.T, c *oci.Client, ref oci.Reference) {
			ocitest.Publish(t, c, tagged(ref, "1.2.3-edge.20261231000000.g0000000"), tree("unsigned\n"), nil)
		}, oci.PromoteOptions{Version: "1.2.3"}, "", "only a signed build is promoted"},
		{"a bad version", nil, oci.PromoteOptions{Version: "v1.2.3"}, "", "want X.Y.Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := ocitest.Client()
			ref := repo(t, true)
			edge := &oci.Publisher{Client: c, Signer: signer.Signer(), Verifier: verifier}
			built, err := edge.Edge(t.Context(), ref, edgeOptions(t, "a\n", commit))
			if err != nil {
				t.Fatal(err)
			}
			if tt.setup != nil {
				tt.setup(t, c, ref)
			}
			p := &oci.Publisher{Client: c, Verifier: verifier}
			res, err := p.Promote(t.Context(), ref, tt.opts)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Promote = %+v, %v; want an error containing %q", res, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Digest != built.Digest || res.Signed || res.Signature == nil || res.From != built.Tags[0].Tag {
				t.Errorf("result = %+v, want %s promoted from %s", res, built.Digest, built.Tags[0].Tag)
			}
			src := &oci.OCISource{Ref: ref.Source(), Channel: oci.ChannelStable, Verifier: verifier, Client: c}
			r, err := src.Resolve(t.Context())
			if err != nil || r.Descriptor.Digest.String() != built.Digest || r.Version != "1.2.3" {
				t.Errorf("stable resolves to %+v, %v; want %s", r, err, built.Digest)
			}
		})
	}
}

func TestPromoteDryRun(t *testing.T) {
	signer := ocitest.NewKeyless(t, releaseIdentity, oci.GitHubIssuer)
	c := ocitest.Client()
	ref := repo(t, true)
	p := &oci.Publisher{Client: c, Signer: signer.Signer(), Verifier: signer.Verifier(oci.DefaultIdentity())}
	if _, err := p.Edge(t.Context(), ref, edgeOptions(t, "a\n", commit)); err != nil {
		t.Fatal(err)
	}
	res, err := p.Promote(t.Context(), ref, oci.PromoteOptions{Version: "1.2.3", DryRun: true})
	if err != nil || res.Tags[0].Action != oci.ActionWouldPromote {
		t.Fatalf("dry run = %+v, %v", res, err)
	}
	if _, err := c.Resolve(t.Context(), tagged(ref, "v1.2.3")); err == nil {
		t.Error("a dry run added the release tag")
	}
}
