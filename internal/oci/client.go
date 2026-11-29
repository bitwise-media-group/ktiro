// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
	"oras.land/oras-go/v2/registry/remote/retry"
)

// The sigstore bundle format cosign v3 attaches as a referrer, which is how
// patchy signs (patchy internal/mirror/sign): an OCI image manifest with
// artifactType BundleMediaType, an empty config, one bundle layer, and the
// signed artifact as its subject.
const (
	// BundleMediaType is a v0.3 sigstore bundle, as layer and artifactType.
	BundleMediaType = "application/vnd.dev.sigstore.bundle.v0.3+json"
	// bundleMediaTypePrefix matches every bundle version cosign has written,
	// including the older application/vnd.dev.sigstore.bundle+json;version=0.3.
	bundleMediaTypePrefix = "application/vnd.dev.sigstore.bundle"
	// CosignSignPredicateType is the in-toto predicate type of the statement
	// `cosign sign` wraps in a bundle's DSSE envelope.
	CosignSignPredicateType = "https://sigstore.dev/cosign/sign/v1"
	// BundleContentAnnotation and BundlePredicateTypeAnnotation are the
	// annotations cosign sets on a bundle referrer.
	BundleContentAnnotation       = "dev.sigstore.bundle.content"
	BundlePredicateTypeAnnotation = "dev.sigstore.bundle.predicateType"
)

// maxBundleBytes caps one bundle layer; a bundle is a few kilobytes.
const maxBundleBytes = 4 << 20

// ErrNoSignature reports an artifact with no sigstore bundle attached.
var ErrNoSignature = errors.New("no sigstore bundle is attached")

// Client reads and writes template artifacts in OCI registries.
type Client struct {
	// Credential returns credentials for a registry. Nil reads the docker
	// credential store (~/.docker/config.json and its helpers, e.g.
	// docker-credential-gcloud for Artifact Registry), as oras and cosign do.
	Credential auth.CredentialFunc
	// PlainHTTP talks HTTP rather than HTTPS: a local registry, or a test's.
	PlainHTTP bool
	// HTTPClient is the transport; nil uses a retrying default.
	HTTPClient *http.Client
}

// repository opens ref's repository.
func (c *Client) repository(ref Reference) (*remote.Repository, error) {
	repo, err := remote.NewRepository(ref.Repo())
	if err != nil {
		return nil, err
	}
	repo.PlainHTTP = c.PlainHTTP
	cred := c.Credential
	if cred == nil {
		store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
		if err != nil {
			return nil, fmt.Errorf("docker credential store: %w", err)
		}
		cred = credentials.Credential(store)
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = retry.DefaultClient
	}
	repo.Client = &auth.Client{Client: hc, Cache: auth.NewCache(), Credential: cred}
	return repo, nil
}

// Tags lists every tag in ref's repository.
func (c *Client) Tags(ctx context.Context, ref Reference) ([]string, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return nil, err
	}
	var tags []string
	err = repo.Tags(ctx, "", func(page []string) error {
		tags = append(tags, page...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list tags of %s: %w", ref.Repo(), err)
	}
	return tags, nil
}

// Resolve returns the manifest descriptor ref names. With both a tag and a
// digest, the tag must point at the digest.
func (c *Client) Resolve(ctx context.Context, ref Reference) (ocispec.Descriptor, error) {
	if ref.Tag == "" && ref.Digest == "" {
		return ocispec.Descriptor{}, fmt.Errorf("%s %w", ref, errNoArtifact)
	}
	repo, err := c.repository(ref)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	target := ref.Digest
	if target == "" {
		target = ref.Tag
	}
	desc, err := repo.Resolve(ctx, target)
	if err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("resolve %s: %w", ref, err)
	}
	if ref.Tag != "" && ref.Digest != "" {
		tagged, err := repo.Resolve(ctx, ref.Tag)
		if err != nil {
			return ocispec.Descriptor{}, fmt.Errorf("resolve %s: %w", ref.Repo()+":"+ref.Tag, err)
		}
		if tagged.Digest != desc.Digest {
			return ocispec.Descriptor{}, fmt.Errorf("%s: tag %s points at %s, not %s", ref.Repo(), ref.Tag,
				tagged.Digest, ref.Digest)
		}
	}
	return desc, nil
}

// Manifest fetches and parses the image manifest desc describes.
func (c *Client) Manifest(ctx context.Context, ref Reference, desc ocispec.Descriptor) (*ocispec.Manifest, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return nil, err
	}
	raw, err := content.FetchAll(ctx, repo.Manifests(), desc)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", ref.WithDigest(desc.Digest.String()), err)
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("fetch %s: manifest: %w", ref.WithDigest(desc.Digest.String()), err)
	}
	return &m, nil
}

// Artifact is a pulled template artifact.
type Artifact struct {
	// Descriptor is the manifest's.
	Descriptor ocispec.Descriptor
	// Manifest is the parsed image manifest.
	Manifest ocispec.Manifest
	// FS is the unpacked tree.
	FS fs.FS
}

// Pull fetches the artifact desc describes from ref's repository, checks
// it is a Flux OCI artifact, and unpacks its tree into memory. Every blob
// is checked against the digest that names it, so a tree pulled by a
// verified manifest digest is the tree that was signed.
func (c *Client) Pull(ctx context.Context, ref Reference, desc ocispec.Descriptor) (*Artifact, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return nil, err
	}
	at := ref.WithDigest(desc.Digest.String()).String()
	raw, err := content.FetchAll(ctx, repo.Manifests(), desc)
	if err != nil {
		return nil, fmt.Errorf("pull %s: %w", at, err)
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("pull %s: manifest: %w", at, err)
	}
	layer, err := CheckManifest(&m)
	if err != nil {
		return nil, fmt.Errorf("pull %s: %w", at, err)
	}
	data, err := content.FetchAll(ctx, repo.Blobs(), layer)
	if err != nil {
		return nil, fmt.Errorf("pull %s: layer: %w", at, err)
	}
	tree, err := Unpack(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pull %s: %w", at, err)
	}
	return &Artifact{Descriptor: desc, Manifest: m, FS: tree}, nil
}

// Bundles returns the sigstore bundles attached to subject through the
// referrers API (or its tag-schema fallback). Referrers that are not
// bundles are skipped; a bundle referrer that cannot be read is an error.
// It returns [ErrNoSignature] when there are none.
func (c *Client) Bundles(ctx context.Context, ref Reference, subject ocispec.Descriptor) ([]*bundle.Bundle, error) {
	repo, err := c.repository(ref)
	if err != nil {
		return nil, err
	}
	at := ref.WithDigest(subject.Digest.String()).String()
	var referrers []ocispec.Descriptor
	err = repo.Referrers(ctx, subject, "", func(page []ocispec.Descriptor) error {
		for _, d := range page {
			// Registries report a referrer's artifactType from the manifest
			// or, lacking one, its config (cosign sets both); one that
			// reports neither is read to find out.
			switch {
			case strings.HasPrefix(d.ArtifactType, bundleMediaTypePrefix),
				d.ArtifactType == "", d.ArtifactType == ocispec.MediaTypeEmptyJSON:
				referrers = append(referrers, d)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list referrers of %s: %w", at, err)
	}
	var out []*bundle.Bundle
	for _, d := range referrers {
		b, err := fetchBundle(ctx, repo, d, subject.Digest)
		if errors.Is(err, errNotBundle) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: signature %s: %w", at, d.Digest, err)
		}
		out = append(out, b)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: %w", at, ErrNoSignature)
	}
	return out, nil
}

// errNotBundle marks a referrer that holds no sigstore bundle.
var errNotBundle = errors.New("not a sigstore bundle")

// fetchBundle reads one bundle referrer of subject.
func fetchBundle(ctx context.Context, repo *remote.Repository, d ocispec.Descriptor,
	subject digest.Digest) (*bundle.Bundle, error) {
	raw, err := content.FetchAll(ctx, repo.Manifests(), d)
	if err != nil {
		return nil, err
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	bundles := 0
	for _, l := range m.Layers {
		if strings.HasPrefix(l.MediaType, bundleMediaTypePrefix) {
			bundles++
		}
	}
	switch {
	case bundles == 0:
		return nil, errNotBundle
	case m.Subject == nil || m.Subject.Digest != subject:
		return nil, errors.New("the referrer's subject is not the artifact")
	case len(m.Layers) != 1:
		return nil, errors.New("a bundle referrer has exactly one layer")
	case m.Layers[0].Size > maxBundleBytes:
		return nil, fmt.Errorf("bundle is %d bytes, over the %d byte limit", m.Layers[0].Size, maxBundleBytes)
	}
	data, err := content.FetchAll(ctx, repo.Blobs(), m.Layers[0])
	if err != nil {
		return nil, err
	}
	var b bundle.Bundle
	if err := b.UnmarshalJSON(data); err != nil {
		return nil, err
	}
	if !b.MinVersion("v0.3") {
		return nil, errors.New("bundle version is older than v0.3")
	}
	return &b, nil
}
