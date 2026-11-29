// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"oras.land/oras-go/v2/registry/remote"
)

// Tag points ref.Tag at desc, which the repository already holds. The
// caller checks that the tag is absent: a registry moves tags freely.
func (c *Client) Tag(ctx context.Context, ref Reference, desc ocispec.Descriptor) error {
	if ref.Tag == "" {
		return fmt.Errorf("tag %s: no tag", ref)
	}
	repo, err := c.repository(ref)
	if err != nil {
		return err
	}
	if err := repo.Tag(ctx, desc, ref.Tag); err != nil {
		return fmt.Errorf("tag %s: %w", ref, err)
	}
	return nil
}

// Push uploads a packed artifact to ref's repository and tags it with
// ref.Tag, if set. Tags never move: pushing a tag that already names a
// different digest fails.
func (c *Client) Push(ctx context.Context, ref Reference, p *Packed) (ocispec.Descriptor, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(p.Manifest, &m); err != nil {
		return ocispec.Descriptor{}, err
	}
	blobs := map[digest.Digest][]byte{m.Config.Digest: p.Config, m.Layers[0].Digest: p.Layer}
	for _, d := range []ocispec.Descriptor{m.Config, m.Layers[0]} {
		if err := pushBlob(ctx, repo, d, blobs[d.Digest]); err != nil {
			return ocispec.Descriptor{}, fmt.Errorf("push %s: %w", ref.Repo(), err)
		}
	}
	if ref.Tag != "" {
		cur, err := repo.Resolve(ctx, ref.Tag)
		switch {
		case err == nil && cur.Digest != p.Descriptor.Digest:
			return ocispec.Descriptor{}, fmt.Errorf("push %s: tag %s already points at %s; tags never move",
				ref.Repo(), ref.Tag, cur.Digest)
		case err == nil:
			return p.Descriptor, nil
		}
		err = repo.PushReference(ctx, p.Descriptor, bytes.NewReader(p.Manifest), ref.Tag)
		if err != nil {
			return ocispec.Descriptor{}, fmt.Errorf("push %s: %w", ref, err)
		}
		return p.Descriptor, nil
	}
	if err := pushManifest(ctx, repo, p.Descriptor, p.Manifest); err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("push %s: %w", ref.Repo(), err)
	}
	return p.Descriptor, nil
}

// AttachBundle attaches a sigstore bundle to subject the way cosign v3
// does, as a referrer manifest; a registry without the referrers API gets
// the sha256-<hex> fallback index tag instead. It is the storage half of
// signing; producing the bundle is the signer's business.
func (c *Client) AttachBundle(ctx context.Context, ref Reference, subject ocispec.Descriptor,
	b *bundle.Bundle, annotations map[string]string) (ocispec.Descriptor, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	data, err := b.MarshalJSON()
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	layer := ocispec.Descriptor{MediaType: BundleMediaType, Digest: digest.FromBytes(data), Size: int64(len(data))}
	empty := ocispec.DescriptorEmptyJSON
	// As cosign does, the config carries the artifactType too, for
	// registries that report a referrer's type from its config.
	config := ocispec.Descriptor{
		MediaType: empty.MediaType, ArtifactType: BundleMediaType, Digest: empty.Digest, Size: empty.Size,
	}
	if err := pushBlob(ctx, repo, config, empty.Data); err != nil {
		return ocispec.Descriptor{}, err
	}
	if err := pushBlob(ctx, repo, layer, data); err != nil {
		return ocispec.Descriptor{}, err
	}
	ann := map[string]string{
		ocispec.AnnotationCreated:     time.Now().UTC().Format(time.RFC3339),
		BundleContentAnnotation:       "dsse-envelope",
		BundlePredicateTypeAnnotation: CosignSignPredicateType,
	}
	maps.Copy(ann, annotations)
	m := ocispec.Manifest{
		SchemaVersion: 2,
		MediaType:     ocispec.MediaTypeImageManifest,
		ArtifactType:  BundleMediaType,
		Config:        config,
		Layers:        []ocispec.Descriptor{layer},
		Subject:       &ocispec.Descriptor{MediaType: subject.MediaType, Digest: subject.Digest, Size: subject.Size},
		Annotations:   ann,
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	desc := ocispec.Descriptor{
		MediaType: ocispec.MediaTypeImageManifest, ArtifactType: BundleMediaType,
		Digest: digest.FromBytes(raw), Size: int64(len(raw)), Annotations: ann,
	}
	if err := pushManifest(ctx, repo, desc, raw); err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("attach bundle to %s: %w", ref.WithDigest(subject.Digest.String()), err)
	}
	return desc, nil
}

// pushBlob uploads a blob unless the registry already has it.
func pushBlob(ctx context.Context, repo *remote.Repository, d ocispec.Descriptor, data []byte) error {
	ok, err := repo.Blobs().Exists(ctx, d)
	if err != nil || ok {
		return err
	}
	return repo.Blobs().Push(ctx, d, bytes.NewReader(data))
}

// pushManifest uploads a manifest by digest unless the registry already
// has it.
func pushManifest(ctx context.Context, repo *remote.Repository, d ocispec.Descriptor, data []byte) error {
	ok, err := repo.Manifests().Exists(ctx, d)
	if err != nil || ok {
		return err
	}
	return repo.Manifests().Push(ctx, d, bytes.NewReader(data))
}
