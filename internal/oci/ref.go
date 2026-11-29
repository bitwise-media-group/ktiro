// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"errors"
	"fmt"
	"strings"

	"github.com/opencontainers/go-digest"
	"oras.land/oras-go/v2/registry"
)

// Scheme prefixes a template's repository in a lock's source field and on
// the command line: oci://<registry>/templates/<name>.
const Scheme = "oci://"

// Reference names a repository in a registry, and optionally one artifact in
// it by tag, digest or both.
type Reference struct {
	// Registry is the host, with its port if any.
	Registry string
	// Repository is the path within the registry, e.g. templates/toolchain.
	Repository string
	// Tag is the tag, or empty.
	Tag string
	// Digest is the manifest digest, "sha256:<hex>", or empty.
	Digest string
}

// ParseReference parses [oci://]<registry>/<repository>[:<tag>][@<digest>].
func ParseReference(s string) (Reference, error) {
	raw := strings.TrimPrefix(s, Scheme)
	var r Reference
	if i := strings.LastIndexByte(raw, '@'); i >= 0 {
		raw, r.Digest = raw[:i], raw[i+1:]
	}
	if i := strings.LastIndexByte(raw, ':'); i > strings.LastIndexByte(raw, '/') {
		raw, r.Tag = raw[:i], raw[i+1:]
	}
	host, repo, ok := strings.Cut(raw, "/")
	if !ok || host == "" || repo == "" {
		return Reference{}, fmt.Errorf("oci reference %q: want [oci://]<registry>/<repository>[:<tag>][@<digest>]", s)
	}
	r.Registry, r.Repository = host, repo
	if err := r.validate(); err != nil {
		return Reference{}, fmt.Errorf("oci reference %q: %w", s, err)
	}
	return r, nil
}

// validate checks each part with the registry's own grammar.
func (r Reference) validate() error {
	ref := registry.Reference{Registry: r.Registry, Repository: r.Repository}
	if err := ref.ValidateRegistry(); err != nil {
		return err
	}
	if err := ref.ValidateRepository(); err != nil {
		return err
	}
	if r.Tag != "" {
		ref.Reference = r.Tag
		if err := ref.ValidateReferenceAsTag(); err != nil {
			return err
		}
	}
	if r.Digest != "" {
		d, err := digest.Parse(r.Digest)
		if err != nil {
			return fmt.Errorf("invalid digest %q: %w", r.Digest, err)
		}
		if d.Algorithm() != digest.SHA256 {
			return fmt.Errorf("digest %q: only sha256 is supported", r.Digest)
		}
	}
	return nil
}

// Repo is the repository without tag or digest: <registry>/<repository>.
func (r Reference) Repo() string {
	return r.Registry + "/" + r.Repository
}

// Source is the repository as a lock records it: oci://<registry>/<repository>.
func (r Reference) Source() string {
	return Scheme + r.Repo()
}

// String is the reference in the form ParseReference reads, without the
// scheme.
func (r Reference) String() string {
	s := r.Repo()
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

// WithDigest returns r pinned to d, keeping its tag.
func (r Reference) WithDigest(d string) Reference {
	r.Digest = d
	return r
}

// errNoArtifact reports a reference that names a repository but no artifact.
var errNoArtifact = errors.New("names no artifact: add :<tag> or @<digest>")
