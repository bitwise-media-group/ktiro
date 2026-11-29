// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package ocitest runs template artifacts through an in-process OCI
// registry and signs them the way patchy does, offline: keylessly with a
// local Fulcio-like CA and Rekor log (sigstore-go's VirtualSigstore), or
// with a key, as patchy-publish's KMS mode does. It is for tests only.
package ocitest

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/registry"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	protobundle "github.com/sigstore/protobuf-specs/gen/pb-go/bundle/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	protodsse "github.com/sigstore/protobuf-specs/gen/pb-go/dsse"
	protorekor "github.com/sigstore/protobuf-specs/gen/pb-go/rekor/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/sign"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/tlog"
	"github.com/sigstore/sigstore-go/pkg/verify"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"oras.land/oras-go/v2/registry/remote/auth"

	"github.com/bitwise-media-group/ktiro/internal/oci"
)

// Registry starts an in-process registry for the test and returns its
// host:port. Without referrers, it lacks the referrers API, so signatures
// go through the sha256-<hex> fallback index, as on older registries.
func Registry(t testing.TB, referrers bool) string {
	t.Helper()
	srv := httptest.NewServer(registry.New(
		registry.Logger(log.New(io.Discard, "", 0)),
		registry.WithReferrersSupport(referrers),
	))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

// Client is a plain-HTTP client with no credentials, for [Registry].
func Client() *oci.Client {
	return &oci.Client{
		PlainHTTP:  true,
		Credential: func(context.Context, string) (auth.Credential, error) { return auth.EmptyCredential, nil },
	}
}

// Signer signs an artifact digest, returning the bundle cosign v3 would.
type Signer interface {
	// Sign signs the manifest digest d.
	Sign(t testing.TB, d ocispec.Descriptor) *bundle.Bundle
}

// Statement is [oci.CosignStatement] for d.
func Statement(t testing.TB, d ocispec.Descriptor) []byte {
	t.Helper()
	data, err := oci.CosignStatement(d)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Keyless is a local sigstore: a Fulcio-like CA issuing certificates for any
// identity, and a Rekor log, both trusted by [Keyless.Verifier]. It signs
// two ways: [Keyless.Sign] builds a bundle directly, and [Keyless.Signer]
// is the production [oci.KeylessSigner] pointed at this sigstore's fake
// Fulcio and Rekor.
type Keyless struct {
	// Sigstore is the virtual instance: the Rekor log, and the CA Sign uses.
	Sigstore *ca.VirtualSigstore
	// Identity and Issuer are what the CAs certify.
	Identity, Issuer string

	fulcio *localCA // the CA Signer's fake Fulcio issues from
}

// localCA is a root and intermediate whose key the test holds, so it can
// certify a key it did not generate (Fulcio certifies the signer's own).
type localCA struct {
	root, intermediate *x509.Certificate
	key                *ecdsa.PrivateKey
}

// NewKeyless starts a local sigstore certifying identity from issuer.
func NewKeyless(t testing.TB, identity, issuer string) *Keyless {
	t.Helper()
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	rootCert, rootKey, err := ca.GenerateRootCa()
	if err != nil {
		t.Fatal(err)
	}
	inter, interKey, err := ca.GenerateFulcioIntermediate(rootCert, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	return &Keyless{Sigstore: vs, Identity: identity, Issuer: issuer,
		fulcio: &localCA{root: rootCert, intermediate: inter, key: interKey}}
}

// As returns a signer on the same sigstore with another identity.
func (k *Keyless) As(identity, issuer string) *Keyless {
	return &Keyless{Sigstore: k.Sigstore, Identity: identity, Issuer: issuer, fulcio: k.fulcio}
}

// trust is the sigstore's trusted material with the fake Fulcio's CA added.
type trust struct {
	*ca.VirtualSigstore
	fulcio root.CertificateAuthority
}

// FulcioCertificateAuthorities trusts both CAs.
func (t trust) FulcioCertificateAuthorities() []root.CertificateAuthority {
	return append(t.VirtualSigstore.FulcioCertificateAuthorities(), t.fulcio)
}

// TrustedMaterial trusts this sigstore's log and both its CAs.
func (k *Keyless) TrustedMaterial() root.TrustedMaterial {
	return trust{VirtualSigstore: k.Sigstore, fulcio: &root.FulcioCertificateAuthority{
		Root: k.fulcio.root, Intermediates: []*x509.Certificate{k.fulcio.intermediate},
		ValidityPeriodStart: time.Now().Add(-time.Hour), ValidityPeriodEnd: time.Now().Add(time.Hour),
	}}
}

// Verifier trusts this sigstore and id. It requires a transparency log
// entry and an observer timestamp, as production does; the local CAs embed
// no SCT, so that requirement alone is dropped.
func (k *Keyless) Verifier(id oci.Identity) *oci.KeylessVerifier {
	return &oci.KeylessVerifier{
		Identity:        id,
		TrustedMaterial: k.TrustedMaterial(),
		Options:         []verify.VerifierOption{verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1)},
	}
}

// Signer is the production keyless signer, with Fulcio and Rekor replaced
// by this sigstore's: no network, no OIDC token.
func (k *Keyless) Signer() *oci.KeylessSigner {
	return &oci.KeylessSigner{
		CertificateProvider: fakeFulcio{k},
		TransparencyLogs:    []sign.Transparency{fakeRekor{k}},
	}
}

// fakeFulcio certifies the signer's key for the Keyless identity.
type fakeFulcio struct{ k *Keyless }

// GetCertificate implements sign.CertificateProvider.
func (f fakeFulcio) GetCertificate(_ context.Context, kp sign.Keypair, _ *sign.CertificateProviderOptions) ([]byte,
	error) {
	// valid from a minute ago for ten minutes, as Fulcio's short-lived ones
	cert, err := ca.GenerateLeafCert(f.k.Identity, f.k.Issuer, time.Now().Add(-time.Minute),
		publicOnly{kp.GetPublicKey()}, f.k.fulcio.intermediate, f.k.fulcio.key)
	if err != nil {
		return nil, err
	}
	return cert.Raw, nil
}

// publicOnly is a crypto.Signer that only knows its public key: what
// GenerateLeafCert reads from the key it certifies.
type publicOnly struct{ pub crypto.PublicKey }

func (p publicOnly) Public() crypto.PublicKey { return p.pub }

func (publicOnly) Sign(io.Reader, []byte, crypto.SignerOpts) ([]byte, error) {
	return nil, errors.New("publicOnly cannot sign")
}

// fakeRekor records a bundle's DSSE envelope in the virtual log.
type fakeRekor struct{ k *Keyless }

// GetTransparencyLogEntry implements sign.Transparency.
func (r fakeRekor) GetTransparencyLogEntry(_ context.Context, certPEM []byte, pb *protobundle.Bundle) error {
	b, err := bundle.NewBundle(pb)
	if err != nil {
		return err
	}
	sc, err := b.SignatureContent()
	if err != nil {
		return err
	}
	certs, err := cryptoutils.UnmarshalCertificatesFromPEM(certPEM)
	if err != nil || len(certs) == 0 {
		return errors.Join(errors.New("fake rekor: no certificate"), err)
	}
	entry, err := r.k.Sigstore.GenerateTlogEntry(certs[0], sc.EnvelopeContent().RawEnvelope(), sc.Signature(),
		time.Now().Unix(), true)
	if err != nil {
		return err
	}
	tle := entry.TransparencyLogEntry()
	if err := r.k.promise(tle); err != nil {
		return err
	}
	pb.VerificationMaterial.TlogEntries = append(pb.VerificationMaterial.TlogEntries, tle)
	return nil
}

// promise adds what the virtual log's entry lacks and a bundle carries: its
// kind and its inclusion promise (the signed entry timestamp).
func (k *Keyless) promise(tle *protorekor.TransparencyLogEntry) error {
	tle.KindVersion = &protorekor.KindVersion{Kind: "dsse", Version: "0.0.1"}
	set, err := k.Sigstore.RekorSignPayload(tlog.RekorPayload{
		Body:           base64.StdEncoding.EncodeToString(tle.GetCanonicalizedBody()),
		IntegratedTime: tle.GetIntegratedTime(),
		LogIndex:       tle.GetLogIndex(),
		LogID:          hex.EncodeToString(tle.GetLogId().GetKeyId()),
	})
	if err != nil {
		return err
	}
	tle.InclusionPromise = &protorekor.InclusionPromise{SignedEntryTimestamp: set}
	return nil
}

// Sign implements [Signer]: a DSSE envelope over [Statement], certified for
// k's identity, with a Rekor entry carrying an inclusion proof and promise.
func (k *Keyless) Sign(t testing.TB, d ocispec.Descriptor) *bundle.Bundle {
	t.Helper()
	// The leaf certificate is valid from now for ten minutes.
	ent, err := k.Sigstore.AttestAtTime(k.Identity, k.Issuer, Statement(t, d), time.Now().Add(time.Minute), true)
	if err != nil {
		t.Fatal(err)
	}
	vc, err := ent.VerificationContent()
	if err != nil {
		t.Fatal(err)
	}
	sc, err := ent.SignatureContent()
	if err != nil {
		t.Fatal(err)
	}
	env := sc.EnvelopeContent().RawEnvelope()
	payload, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := base64.StdEncoding.DecodeString(env.Signatures[0].Sig)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ent.TlogEntries()
	if err != nil {
		t.Fatal(err)
	}
	tle := entries[0].TransparencyLogEntry()
	if err := k.promise(tle); err != nil {
		t.Fatal(err)
	}
	b, err := bundle.NewBundle(&protobundle.Bundle{
		MediaType: oci.BundleMediaType,
		VerificationMaterial: &protobundle.VerificationMaterial{
			Content: &protobundle.VerificationMaterial_Certificate{
				Certificate: &protocommon.X509Certificate{RawBytes: vc.Certificate().Raw},
			},
			TlogEntries: []*protorekor.TransparencyLogEntry{tle},
		},
		Content: &protobundle.Bundle_DsseEnvelope{DsseEnvelope: &protodsse.Envelope{
			Payload: payload, PayloadType: env.PayloadType,
			Signatures: []*protodsse.Signature{{Sig: sig, Keyid: env.Signatures[0].KeyID}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Key signs with one key and no log, as patchy signs with a KMS key.
type Key struct {
	keypair *sign.EphemeralKeypair
}

// NewKey generates a signing key.
func NewKey(t testing.TB) *Key {
	t.Helper()
	kp, err := sign.NewEphemeralKeypair(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Key{keypair: kp}
}

// Verifier trusts the key.
func (k *Key) Verifier() *oci.KeyVerifier {
	return &oci.KeyVerifier{PublicKey: k.keypair.GetPublicKey()}
}

// Signer is the production key signer over this key.
func (k *Key) Signer() *oci.KeySigner {
	return &oci.KeySigner{Keypair: k.keypair}
}

// PublicKeyPEM is the public key, as cosign.pub holds it.
func (k *Key) PublicKeyPEM(t testing.TB) []byte {
	t.Helper()
	pem, err := cryptoutils.MarshalPublicKeyToPEM(k.keypair.GetPublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return pem
}

// Sign implements [Signer] through [Key.Signer].
func (k *Key) Sign(t testing.TB, d ocispec.Descriptor) *bundle.Bundle {
	t.Helper()
	b, err := k.Signer().Sign(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Publish packs tree, pushes it to ref (tagged with ref.Tag, if set), and,
// with a signer, attaches its signature. It returns the manifest's
// descriptor.
func Publish(t testing.TB, c *oci.Client, ref oci.Reference, tree fs.FS, s Signer) ocispec.Descriptor {
	t.Helper()
	p, err := oci.Pack(tree, map[string]string{oci.SourceAnnotation: "https://github.com/bitwise-media-group/ktiro"})
	if err != nil {
		t.Fatal(err)
	}
	desc, err := c.Push(t.Context(), ref, p)
	if err != nil {
		t.Fatal(err)
	}
	if s != nil {
		Attach(t, c, ref, desc, s.Sign(t, desc))
	}
	return desc
}

// Attach attaches b to subject.
func Attach(t testing.TB, c *oci.Client, ref oci.Reference, subject ocispec.Descriptor, b *bundle.Bundle) {
	t.Helper()
	if _, err := c.AttachBundle(t.Context(), ref, subject, b, nil); err != nil {
		t.Fatal(err)
	}
}

// Tag adds tag to an already-pushed artifact, as `patchy build promote`
// adds vX.Y.Z to an edge build.
func Tag(t testing.TB, c *oci.Client, ref oci.Reference, tree fs.FS, tag string) ocispec.Descriptor {
	t.Helper()
	ref.Tag = tag
	return Publish(t, c, ref, tree, nil)
}
