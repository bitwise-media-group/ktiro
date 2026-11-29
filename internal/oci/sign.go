// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"crypto"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	protocommon "github.com/sigstore/protobuf-specs/gen/pb-go/common/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/sign"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"github.com/sigstore/sigstore/pkg/signature"
)

// The public sigstore services keyless signing uses, as patchy pins them
// (patchy internal/mirror/sign/sign.go): Fulcio for the certificate and the
// Rekor v1 log for the transparency entry, whose integrated time is the
// signing-time evidence; no timestamp authority.
const (
	PublicGoodFulcioURL = "https://fulcio.sigstore.dev"
	PublicGoodRekorURL  = "https://rekor.sigstore.dev"
	// SigstoreAudience is the audience Fulcio requires of an OIDC token.
	SigstoreAudience = "sigstore"
)

// intotoPayloadType is the DSSE payload type of an in-toto statement.
const intotoPayloadType = "application/vnd.in-toto+json"

// serviceTimeout bounds one request to Fulcio or Rekor, retries included.
const serviceTimeout = time.Minute

// Signer signs an artifact's manifest digest, producing the sigstore bundle
// [Client.AttachBundle] attaches.
type Signer interface {
	// Sign returns a bundle whose DSSE envelope signs [CosignStatement]
	// for subject.
	Sign(ctx context.Context, subject ocispec.Descriptor) (*bundle.Bundle, error)
}

// CosignStatement is the in-toto statement `cosign sign` signs for an image
// digest in its v3 bundle format: the digest as the only subject, predicate
// type https://sigstore.dev/cosign/sign/v1 and an empty predicate (cosign
// cmd/cosign/cli/sign/sign.go, signDigestBundle).
func CosignStatement(subject ocispec.Descriptor) ([]byte, error) {
	if err := subject.Digest.Validate(); err != nil {
		return nil, fmt.Errorf("subject digest: %w", err)
	}
	return json.Marshal(map[string]any{
		"_type": "https://in-toto.io/Statement/v1",
		"subject": []any{map[string]any{
			"digest": map[string]string{subject.Digest.Algorithm().String(): subject.Digest.Encoded()},
		}},
		"predicateType": CosignSignPredicateType,
		"predicate":     map[string]any{},
	})
}

// signStatement signs subject's statement with kp and opts.
func signStatement(subject ocispec.Descriptor, kp sign.Keypair, opts sign.BundleOptions) (*bundle.Bundle, error) {
	statement, err := CosignStatement(subject)
	if err != nil {
		return nil, err
	}
	pb, err := sign.Bundle(&sign.DSSEData{Data: statement, PayloadType: intotoPayloadType}, kp, opts)
	if err != nil {
		return nil, fmt.Errorf("sign %s: %w", subject.Digest, err)
	}
	return bundle.NewBundle(pb)
}

// TokenSource returns an OIDC identity token for Fulcio.
type TokenSource func(ctx context.Context) (string, error)

// GitHubActionsToken requests the job's OIDC token for audience from the
// Actions runtime (ACTIONS_ID_TOKEN_REQUEST_URL and _TOKEN, present when the
// job grants id-token: write). Its subject is the job's workflow ref, which
// Fulcio certifies as https://github.com/<job_workflow_ref>.
func GitHubActionsToken(audience string) TokenSource {
	return func(ctx context.Context) (string, error) {
		reqURL, bearer := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL"), os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
		if reqURL == "" || bearer == "" {
			return "", errors.New("keyless signing needs a GitHub Actions OIDC token: ACTIONS_ID_TOKEN_REQUEST_URL " +
				"is unset (grant the job id-token: write)")
		}
		u, err := url.Parse(reqURL)
		if err != nil {
			return "", fmt.Errorf("ACTIONS_ID_TOKEN_REQUEST_URL: %w", err)
		}
		q := u.Query()
		q.Set("audience", audience)
		u.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("request the actions OIDC token: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", fmt.Errorf("request the actions OIDC token: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("request the actions OIDC token: %s", resp.Status)
		}
		var tok struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(body, &tok); err != nil || tok.Value == "" {
			return "", errors.New("request the actions OIDC token: no token in the response")
		}
		return tok.Value, nil
	}
}

// KeylessSigner signs with an ephemeral key certified by Fulcio for the
// ambient OIDC identity, and records the signature in Rekor: what patchy's
// keyless provider does through `cosign sign` with tlog upload on. The
// bundle verifies with [KeylessVerifier], cosign and Kyverno alike.
type KeylessSigner struct {
	// Token is the OIDC token Fulcio exchanges; nil uses
	// [GitHubActionsToken] with [SigstoreAudience].
	Token TokenSource
	// CertificateProvider issues the certificate; nil uses Fulcio at
	// [PublicGoodFulcioURL].
	CertificateProvider sign.CertificateProvider
	// TransparencyLogs record the signature; nil uses Rekor v1 at
	// [PublicGoodRekorURL].
	TransparencyLogs []sign.Transparency
}

// Sign implements [Signer].
func (s *KeylessSigner) Sign(ctx context.Context, subject ocispec.Descriptor) (*bundle.Bundle, error) {
	kp, err := sign.NewEphemeralKeypair(nil)
	if err != nil {
		return nil, err
	}
	cp := s.CertificateProvider
	if cp == nil {
		cp = sign.NewFulcio(&sign.FulcioOptions{BaseURL: PublicGoodFulcioURL, Timeout: serviceTimeout, Retries: 2})
	}
	logs := s.TransparencyLogs
	if logs == nil {
		logs = []sign.Transparency{sign.NewRekor(&sign.RekorOptions{
			BaseURL: PublicGoodRekorURL, Timeout: serviceTimeout, Retries: 2, Version: 1,
		})}
	}
	var token string
	if s.Token != nil || s.CertificateProvider == nil {
		source := s.Token
		if source == nil {
			source = GitHubActionsToken(SigstoreAudience)
		}
		if token, err = source(ctx); err != nil {
			return nil, err
		}
	}
	return signStatement(subject, kp, sign.BundleOptions{
		CertificateProvider:        cp,
		CertificateProviderOptions: &sign.CertificateProviderOptions{IDToken: token},
		TransparencyLogs:           logs,
		Context:                    ctx,
	})
}

// KeySigner signs with one key and no transparency log or timestamp, as
// patchy's kms provider does (`cosign sign --key`, its signing config
// naming no services). The bundle verifies with [KeyVerifier].
type KeySigner struct {
	// Keypair signs; [NewKMSSigner] builds one over a KMS key.
	Keypair sign.Keypair
}

// Sign implements [Signer].
func (s *KeySigner) Sign(ctx context.Context, subject ocispec.Descriptor) (*bundle.Bundle, error) {
	if s.Keypair == nil {
		return nil, errors.New("key signing needs a key")
	}
	return signStatement(subject, s.Keypair, sign.BundleOptions{Context: ctx})
}

// NewKMSSigner signs with the gcpkms:// or awskms:// key uri names, through
// the ambient cloud credentials.
func NewKMSSigner(ctx context.Context, uri string) (*KeySigner, error) {
	backend, err := openKMS(ctx, uri)
	if err != nil {
		return nil, err
	}
	kp, err := newKMSKeypair(backend)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", uri, err)
	}
	return &KeySigner{Keypair: kp}, nil
}

// kmsBackend is a KMS key: its public half, and signing a digest with it.
type kmsBackend interface {
	publicKey() crypto.PublicKey
	signDigest(ctx context.Context, digest []byte, h crypto.Hash) ([]byte, error)
	close() error
}

// kmsKeypair adapts a KMS key to sigstore-go's Keypair. The signing
// algorithm follows the key: ECDSA P-256/SHA-256, P-384/SHA-384, or RSA
// PKCS#1 v1.5 with SHA-256, the defaults sigstore assigns each key type.
type kmsKeypair struct {
	backend kmsBackend
	alg     signature.AlgorithmDetails
	hint    []byte
}

// newKMSKeypair inspects the backend's key.
func newKMSKeypair(b kmsBackend) (*kmsKeypair, error) {
	pub := b.publicKey()
	alg, err := signature.GetDefaultAlgorithmDetails(pub)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(der)
	return &kmsKeypair{backend: b, alg: alg, hint: []byte(base64.StdEncoding.EncodeToString(sum[:]))}, nil
}

func (k *kmsKeypair) GetHashAlgorithm() protocommon.HashAlgorithm { return k.alg.GetProtoHashType() }

func (k *kmsKeypair) GetSigningAlgorithm() protocommon.PublicKeyDetails {
	return k.alg.GetSignatureAlgorithm()
}

func (k *kmsKeypair) GetHint() []byte { return k.hint }

func (k *kmsKeypair) GetKeyAlgorithm() string {
	switch k.alg.GetKeyType() {
	case signature.ECDSA:
		return "ECDSA"
	case signature.RSA:
		return "RSA"
	}
	return ""
}

func (k *kmsKeypair) GetPublicKey() crypto.PublicKey { return k.backend.publicKey() }

func (k *kmsKeypair) GetPublicKeyPem() (string, error) {
	pem, err := cryptoutils.MarshalPublicKeyToPEM(k.backend.publicKey())
	return string(pem), err
}

// SignData hashes data and has the KMS sign the digest.
func (k *kmsKeypair) SignData(ctx context.Context, data []byte) ([]byte, []byte, error) {
	h := k.alg.GetHashType()
	if h == crypto.Hash(0) {
		return nil, nil, errors.New("kms keys must sign a digest")
	}
	hasher := h.New()
	hasher.Write(data)
	digest := hasher.Sum(nil)
	sig, err := k.backend.signDigest(ctx, digest, h)
	if err != nil {
		return nil, nil, err
	}
	return sig, digest, nil
}
