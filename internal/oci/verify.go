// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"crypto"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"github.com/sigstore/sigstore/pkg/signature"
)

// Identity defaults: the keyless identity ktiro's own release workflow signs
// with, which the cluster policies also hold ktiro's artifacts to.
const (
	// GitHubIssuer is GitHub Actions' OIDC issuer, the certificate issuer of
	// every keyless signature a workflow makes (patchy's default too).
	GitHubIssuer = "https://token.actions.githubusercontent.com"
	// DefaultSubjectRegexp is this repository's release workflow on main:
	// ktiro-app-manifests' modules/google image_signed_identity_subject
	// default, which reaches the verify-ktiro-signature Kyverno policy as
	// KTIRO_IMAGE_SUBJECT.
	DefaultSubjectRegexp = `^https://github\.com/bitwise-media-group/ktiro/` +
		`\.github/workflows/release\.yaml@refs/heads/main$`
)

// ErrUnverified reports an artifact none of whose bundles verifies.
var ErrUnverified = errors.New("no signature verifies")

// Verifier checks an artifact's signatures.
type Verifier interface {
	// Verify succeeds when at least one of bundles is a valid signature
	// over subject's digest by the identity or key the verifier trusts,
	// and describes that signature.
	Verify(ctx context.Context, subject ocispec.Descriptor, bundles []*bundle.Bundle) (*Signature, error)
}

// Signature describes the bundle that verified.
type Signature struct {
	// Identity is the certificate's subject alternative name (keyless), or
	// "key" for a key-signed bundle.
	Identity string
	// Issuer is the certificate's OIDC issuer; empty for a key.
	Issuer string
}

// Identity is the keyless signer to trust: a Fulcio certificate's subject
// alternative name and OIDC issuer, each matched exactly or by regexp. As in
// cosign, a regexp is unanchored unless it anchors itself.
type Identity struct {
	// Subject is the exact certificate identity, e.g.
	// https://github.com/<org>/<repo>/.github/workflows/release.yaml@refs/heads/main.
	Subject string
	// SubjectRegexp matches the certificate identity instead.
	SubjectRegexp string
	// Issuer is the exact OIDC issuer.
	Issuer string
	// IssuerRegexp matches the OIDC issuer instead.
	IssuerRegexp string
}

// DefaultIdentity is ktiro's release workflow on main, issued by GitHub.
func DefaultIdentity() Identity {
	return Identity{SubjectRegexp: DefaultSubjectRegexp, Issuer: GitHubIssuer}
}

// certificateIdentity converts the identity for sigstore-go, refusing one
// that would match any signer.
func (id Identity) certificateIdentity() (verify.CertificateIdentity, error) {
	if id.Subject == "" && id.SubjectRegexp == "" {
		return verify.CertificateIdentity{}, errors.New("keyless verification needs a certificate identity")
	}
	if id.Issuer == "" && id.IssuerRegexp == "" {
		return verify.CertificateIdentity{}, errors.New("keyless verification needs an OIDC issuer")
	}
	return verify.NewShortCertificateIdentity(id.Issuer, id.IssuerRegexp, id.Subject, id.SubjectRegexp)
}

// String describes the identity for messages.
func (id Identity) String() string {
	s := id.Subject
	if s == "" {
		s = "~" + id.SubjectRegexp
	}
	i := id.Issuer
	if i == "" {
		i = "~" + id.IssuerRegexp
	}
	return s + " (issuer " + i + ")"
}

// KeylessVerifier verifies Fulcio-certified signatures against an
// [Identity], as `cosign verify --certificate-identity-regexp
// --certificate-oidc-issuer` does.
type KeylessVerifier struct {
	// Identity is the signer to trust; the zero value is refused.
	Identity Identity
	// TrustedMaterial holds the Fulcio, Rekor, CT log and TSA keys. Nil
	// fetches the sigstore public-good trusted root through TUF once,
	// caching it under ~/.sigstore, as cosign does.
	TrustedMaterial root.TrustedMaterial
	// Options are the verifier's requirements. Nil requires what a public
	// keyless signature carries: an embedded SCT, a transparency log entry,
	// and an observer timestamp (the log's or a TSA's).
	Options []verify.VerifierOption

	once     sync.Once
	verifier *verify.Verifier
	err      error
}

// NewKeylessVerifier verifies against id with the public-good trusted root.
func NewKeylessVerifier(id Identity) *KeylessVerifier {
	return &KeylessVerifier{Identity: id}
}

// init builds the sigstore verifier once.
func (v *KeylessVerifier) init() (*verify.Verifier, error) {
	v.once.Do(func() {
		tm := v.TrustedMaterial
		if tm == nil {
			if tm, v.err = root.FetchTrustedRoot(); v.err != nil {
				v.err = fmt.Errorf("fetch the sigstore trusted root: %w", v.err)
				return
			}
		}
		opts := v.Options
		if opts == nil {
			opts = []verify.VerifierOption{
				verify.WithSignedCertificateTimestamps(1),
				verify.WithTransparencyLog(1),
				verify.WithObserverTimestamps(1),
			}
		}
		v.verifier, v.err = verify.NewVerifier(tm, opts...)
	})
	return v.verifier, v.err
}

// Verify implements [Verifier].
func (v *KeylessVerifier) Verify(_ context.Context, subject ocispec.Descriptor,
	bundles []*bundle.Bundle) (*Signature, error) {
	id, err := v.Identity.certificateIdentity()
	if err != nil {
		return nil, err
	}
	sv, err := v.init()
	if err != nil {
		return nil, err
	}
	return verifyAny(sv, subject, bundles, verify.WithCertificateIdentity(id), "signed by "+v.Identity.String())
}

// KeyVerifier verifies signatures made with one key, as `cosign verify
// --key` does: a KMS key (patchy-publish's signing-kms-key, the signing
// mode of clusters with cluster.keyed) or a cosign key pair. Key signatures
// carry no certificate and, as patchy signs them, no transparency log entry.
type KeyVerifier struct {
	// PublicKey is the key's public half.
	PublicKey crypto.PublicKey
	// Options are the verifier's requirements. Nil requires none beyond the
	// signature: no log entry and no timestamp.
	Options []verify.VerifierOption
}

// Verify implements [Verifier].
func (v *KeyVerifier) Verify(_ context.Context, subject ocispec.Descriptor,
	bundles []*bundle.Bundle) (*Signature, error) {
	if v.PublicKey == nil {
		return nil, errors.New("key verification needs a public key")
	}
	sv, err := signature.LoadDefaultVerifier(v.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("public key: %w", err)
	}
	key := root.NewExpiringKey(sv, time.Time{}, time.Time{})
	tm := root.NewTrustedPublicKeyMaterial(func(string) (root.TimeConstrainedVerifier, error) { return key, nil })
	opts := v.Options
	if opts == nil {
		opts = []verify.VerifierOption{verify.WithNoObserverTimestamps()}
	}
	verifier, err := verify.NewVerifier(tm, opts...)
	if err != nil {
		return nil, err
	}
	return verifyAny(verifier, subject, bundles, verify.WithKey(), "signed by the key")
}

// verifyAny returns the first bundle that verifies over subject's digest,
// or every bundle's failure.
func verifyAny(sv *verify.Verifier, subject ocispec.Descriptor, bundles []*bundle.Bundle,
	policy verify.PolicyOption, want string) (*Signature, error) {
	if len(bundles) == 0 {
		return nil, ErrNoSignature
	}
	if err := subject.Digest.Validate(); err != nil {
		return nil, fmt.Errorf("subject digest: %w", err)
	}
	sum, err := hex.DecodeString(subject.Digest.Encoded())
	if err != nil {
		return nil, fmt.Errorf("subject digest: %w", err)
	}
	artifact := verify.WithArtifactDigest(subject.Digest.Algorithm().String(), sum)
	errs := make([]error, 0, len(bundles))
	for i, b := range bundles {
		res, err := sv.Verify(b, verify.NewPolicy(artifact, policy))
		if err != nil {
			errs = append(errs, fmt.Errorf("bundle %d: %w", i+1, err))
			continue
		}
		sig := &Signature{Identity: "key"}
		if res.Signature != nil && res.Signature.Certificate != nil {
			sig.Identity = res.Signature.Certificate.SubjectAlternativeName
			sig.Issuer = res.Signature.Certificate.Issuer
		}
		return sig, nil
	}
	return nil, fmt.Errorf("%s: %w %s: %w", subject.Digest, ErrUnverified, want, errors.Join(errs...))
}
