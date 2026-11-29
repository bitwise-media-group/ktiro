// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sync"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

// OCISource is a template published as a signed OCI artifact. Fetch
// resolves it to a digest, verifies its signature, and only then pulls the
// tree, so nothing unverified reaches the template engine.
//
// Exactly one of Channel, Tag and Digest picks the artifact, or Ref carries
// a :tag or @digest itself.
type OCISource struct {
	// Ref is the repository, [oci://]<registry>/templates/<name>, as a
	// lock's source records it; it may carry a :tag or @digest.
	Ref string
	// Channel resolves to the channel's newest tag.
	Channel Channel
	// Tag names a tag.
	Tag string
	// Digest names the manifest digest, as a lock records it.
	Digest string
	// Version is recorded for the template when set, e.g. the version a
	// lock recorded for its digest. Otherwise it comes from the tag
	// ([TagVersion]), or, pulled by digest alone, from the template's
	// manifest.
	Version string
	// Verifier checks the signature; it is required.
	Verifier Verifier
	// Client reaches the registry; nil uses a default [Client].
	Client *Client

	mu       sync.Mutex
	resolved *Resolved
	fetched  *Artifact
	sig      *Signature
}

// Resolved is the artifact a source picked.
type Resolved struct {
	// Ref names the artifact: its repository, the tag it was resolved
	// through (if any), and its digest.
	Ref Reference
	// Descriptor is the manifest's.
	Descriptor ocispec.Descriptor
	// Version is the template version to record.
	Version string
}

// client returns the source's client.
func (s *OCISource) client() *Client {
	if s.Client == nil {
		return &Client{}
	}
	return s.Client
}

// reference parses Ref and folds in Tag or Digest, without resolving a
// channel.
func (s *OCISource) reference() (Reference, error) {
	ref, err := ParseReference(s.Ref)
	if err != nil {
		return Reference{}, err
	}
	picks := 0
	for _, set := range []bool{s.Channel != "", s.Tag != "" || ref.Tag != "", s.Digest != "" || ref.Digest != ""} {
		if set {
			picks++
		}
	}
	switch {
	case picks == 0:
		return Reference{}, fmt.Errorf("%s: pick the artifact with a channel, a tag or a digest", s.Ref)
	case s.Channel != "" && picks > 1:
		return Reference{}, fmt.Errorf("%s: a channel picks the artifact itself; drop the tag or digest", s.Ref)
	case s.Tag != "" && ref.Tag != "" && s.Tag != ref.Tag, s.Digest != "" && ref.Digest != "" && s.Digest != ref.Digest:
		return Reference{}, fmt.Errorf("%s: names a different artifact from the tag or digest given", s.Ref)
	}
	if s.Channel != "" {
		if _, err := ParseChannel(string(s.Channel)); err != nil {
			return Reference{}, err
		}
	}
	if s.Tag != "" {
		ref.Tag = s.Tag
	}
	if s.Digest != "" {
		ref.Digest = s.Digest
	}
	return ref, ref.validate()
}

// Resolve picks the artifact: the channel's newest tag, the tag, or the
// digest, resolved to its manifest descriptor. The result is cached.
func (s *OCISource) Resolve(ctx context.Context) (*Resolved, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolve(ctx)
}

// resolve is Resolve with s.mu held.
func (s *OCISource) resolve(ctx context.Context) (*Resolved, error) {
	if s.resolved != nil {
		return s.resolved, nil
	}
	ref, err := s.reference()
	if err != nil {
		return nil, err
	}
	c := s.client()
	if s.Channel != "" {
		tags, err := c.Tags(ctx, ref)
		if err != nil {
			return nil, err
		}
		if ref.Tag, err = s.Channel.Newest(tags); err != nil {
			return nil, fmt.Errorf("%s: %w", ref.Repo(), err)
		}
	}
	desc, err := c.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	version := s.Version
	if version == "" && ref.Tag != "" {
		version = TagVersion(ref.Tag)
	}
	s.resolved = &Resolved{Ref: ref.WithDigest(desc.Digest.String()), Descriptor: desc, Version: version}
	return s.resolved, nil
}

// Verify resolves the artifact and verifies its signature, without
// pulling it.
func (s *OCISource) Verify(ctx context.Context) (*Resolved, *Signature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verify(ctx)
}

// verify is Verify with s.mu held.
func (s *OCISource) verify(ctx context.Context) (*Resolved, *Signature, error) {
	if s.Verifier == nil {
		return nil, nil, errors.New("oci source: no verifier: every template artifact is verified before use")
	}
	r, err := s.resolve(ctx)
	if err != nil {
		return nil, nil, err
	}
	if s.sig != nil {
		return r, s.sig, nil
	}
	bundles, err := s.client().Bundles(ctx, r.Ref, r.Descriptor)
	if err != nil {
		return nil, nil, err
	}
	sig, err := s.Verifier.Verify(ctx, r.Descriptor, bundles)
	if err != nil {
		return nil, nil, fmt.Errorf("verify %s: %w", r.Ref, err)
	}
	s.sig = sig
	return r, sig, nil
}

// Pull resolves, verifies and pulls the artifact. The result is cached, so
// rendering a source twice pulls it once.
func (s *OCISource) Pull(ctx context.Context) (*Resolved, *Artifact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, _, err := s.verify(ctx)
	if err != nil {
		return nil, nil, err
	}
	if s.fetched == nil {
		if s.fetched, err = s.client().Pull(ctx, r.Ref, r.Descriptor); err != nil {
			return nil, nil, err
		}
	}
	return r, s.fetched, nil
}

// Signature is the verified signature, once Verify, Pull or Fetch has run.
func (s *OCISource) Signature() *Signature {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sig
}

// Fetch implements [template.Source]. The origin records the repository as
// oci://<registry>/<repository>, the manifest digest, and the version.
func (s *OCISource) Fetch(ctx context.Context) (fs.FS, template.Origin, error) {
	r, a, err := s.Pull(ctx)
	if err != nil {
		return nil, template.Origin{}, err
	}
	return a.FS, template.Origin{
		Source:  r.Ref.Source(),
		Version: r.Version,
		Digest:  r.Descriptor.Digest.String(),
		// The lock records the channel a source follows. Trust is recorded by the caller that chose the verifier
		// (the CLI wraps the source); Verifier does not yet report the trust it enforces.
		Channel: string(s.Channel),
	}, nil
}
