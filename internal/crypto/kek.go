// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/tink-crypto/tink-go/v2/tink"
)

// Key URI schemes. The ktiro schemes are the gocloud.dev secrets URL schemes
// the Tenant CRD stores in spec.kms.keyURI (plus fakekms for tests and local
// development); the tink schemes are what tink's KMS clients accept.
const (
	SchemeGCPKMS  = "gcpkms"
	SchemeAWSKMS  = "awskms"
	SchemeFakeKMS = "fakekms"

	tinkGCPPrefix  = "gcp-kms://"
	tinkAWSPrefix  = "aws-kms://"
	tinkFakePrefix = "fake-kms://"
)

var (
	// ErrUnsupportedKeyURI reports a KEK URI whose scheme no provider
	// handles, or whose shape is wrong for its scheme.
	ErrUnsupportedKeyURI = errors.New("crypto: unsupported KEK URI")

	gcpKeyName = regexp.MustCompile(`^projects/[^/?#]+/locations/[^/?#]+/keyRings/[^/?#]+/cryptoKeys/[^/?#]+$`)
	awsKeyARN  = regexp.MustCompile(`^arn:(aws[a-zA-Z0-9-]*):kms:([a-z0-9-]+):[0-9]{12}:(key|alias)/.+$`)
	awsRegion  = regexp.MustCompile(`^[a-z0-9-]+$`)
)

// KEKProvider returns the key-encryption key a URI names, as a tink AEAD
// that wraps and unwraps DEK keysets. Credentials are ambient (Workload
// Identity on GKE, IRSA on EKS): no provider reads a key file.
type KEKProvider interface {
	// KEK returns the AEAD for keyURI, in the ktiro (gocloud) form or
	// tink's own form; see ParseKeyURI.
	KEK(ctx context.Context, keyURI string) (tink.AEAD, error)
}

// KEKVersioner is implemented by a KEKProvider that can say which version of
// a KEK currently encrypts. The keyring records it with every wrapped DEK, and
// the rewrap job re-wraps each DEK whose recorded version differs from it. A
// provider that cannot tell for a URI returns an error matching
// errors.ErrUnsupported, and the keyring falls back to Config.KEKGeneration.
type KEKVersioner interface {
	// KEKVersion returns an opaque token naming the KEK version that
	// encrypts under keyURI now. Equal tokens mean the same key version.
	KEKVersion(ctx context.Context, keyURI string) (string, error)
}

// KeyURI is a KEK URI parsed into what a tink KMS client needs.
type KeyURI struct {
	// Scheme is the ktiro scheme: gcpkms, awskms or fakekms.
	Scheme string
	// Tink is the URI in tink's form: gcp-kms://, aws-kms:// or
	// fake-kms://.
	Tink string
	// Region is the AWS region the key lives in; empty for other schemes.
	Region string
}

// ParseKeyURI maps a KEK URI onto tink's form. It accepts the gocloud.dev
// forms the Tenant CRD stores:
//
//	gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>
//	awskms://<key id, alias/<name>, or key or alias ARN>?region=<region>
//	awskms:///arn:aws:kms:<region>:<account>:key/<id>
//	fakekms://<base64url keyset>   (tests and local development only)
//
// and tink's own gcp-kms://, aws-kms:// and fake-kms:// forms unchanged. An
// AWS ARN carries its region; any other AWS key id needs ?region=, and a
// region that disagrees with the ARN's is rejected.
func ParseKeyURI(keyURI string) (KeyURI, error) {
	scheme, rest, ok := strings.Cut(keyURI, "://")
	if !ok {
		return KeyURI{}, fmt.Errorf("%w: %q has no scheme", ErrUnsupportedKeyURI, keyURI)
	}
	switch strings.ToLower(scheme) {
	case SchemeGCPKMS, "gcp-kms":
		if !gcpKeyName.MatchString(rest) {
			return KeyURI{}, fmt.Errorf("%w: %q is not a Cloud KMS crypto key "+
				"(projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>)", ErrUnsupportedKeyURI, keyURI)
		}
		return KeyURI{Scheme: SchemeGCPKMS, Tink: tinkGCPPrefix + rest}, nil
	case SchemeAWSKMS, "aws-kms":
		return parseAWSKeyURI(keyURI, rest)
	case SchemeFakeKMS, "fake-kms":
		if rest == "" {
			return KeyURI{}, fmt.Errorf("%w: %q carries no fake keyset", ErrUnsupportedKeyURI, keyURI)
		}
		return KeyURI{Scheme: SchemeFakeKMS, Tink: tinkFakePrefix + rest}, nil
	default:
		return KeyURI{}, fmt.Errorf("%w: scheme %q", ErrUnsupportedKeyURI, scheme)
	}
}

func parseAWSKeyURI(keyURI, rest string) (KeyURI, error) {
	keyID, rawQuery, _ := strings.Cut(rest, "?")
	keyID = strings.TrimPrefix(keyID, "/")
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return KeyURI{}, fmt.Errorf("%w: %q: %v", ErrUnsupportedKeyURI, keyURI, err)
	}
	for name := range query {
		if name != "region" {
			return KeyURI{}, fmt.Errorf("%w: %q: unknown parameter %q", ErrUnsupportedKeyURI, keyURI, name)
		}
	}
	region := query.Get("region")
	if keyID == "" {
		return KeyURI{}, fmt.Errorf("%w: %q names no key", ErrUnsupportedKeyURI, keyURI)
	}
	if m := awsKeyARN.FindStringSubmatch(keyID); m != nil {
		if region != "" && region != m[2] {
			return KeyURI{}, fmt.Errorf("%w: %q: region %q disagrees with the ARN's %q",
				ErrUnsupportedKeyURI, keyURI, region, m[2])
		}
		region = m[2]
	} else if strings.HasPrefix(keyID, "arn:") {
		return KeyURI{}, fmt.Errorf("%w: %q is not an AWS KMS key or alias ARN", ErrUnsupportedKeyURI, keyURI)
	}
	if !awsRegion.MatchString(region) {
		return KeyURI{}, fmt.Errorf("%w: %q needs ?region= (or an ARN)", ErrUnsupportedKeyURI, keyURI)
	}
	return KeyURI{Scheme: SchemeAWSKMS, Tink: tinkAWSPrefix + keyID, Region: region}, nil
}

// KEKProviders routes each KEK URI to the provider for its scheme (gcpkms,
// awskms, fakekms). It implements KEKVersioner by delegating to the routed
// provider when that provider does.
type KEKProviders map[string]KEKProvider

var (
	_ KEKProvider  = KEKProviders(nil)
	_ KEKVersioner = KEKProviders(nil)
)

// KEK implements KEKProvider.
func (m KEKProviders) KEK(ctx context.Context, keyURI string) (tink.AEAD, error) {
	p, err := m.route(keyURI)
	if err != nil {
		return nil, err
	}
	return p.KEK(ctx, keyURI)
}

// KEKVersion implements KEKVersioner; it fails with errors.ErrUnsupported
// when the routed provider does not version its keys.
func (m KEKProviders) KEKVersion(ctx context.Context, keyURI string) (string, error) {
	p, err := m.route(keyURI)
	if err != nil {
		return "", err
	}
	v, ok := p.(KEKVersioner)
	if !ok {
		return "", errors.ErrUnsupported
	}
	return v.KEKVersion(ctx, keyURI)
}

func (m KEKProviders) route(keyURI string) (KEKProvider, error) {
	u, err := ParseKeyURI(keyURI)
	if err != nil {
		return nil, err
	}
	p, ok := m[u.Scheme]
	if !ok || p == nil {
		return nil, fmt.Errorf("%w: no %s provider is configured", ErrUnsupportedKeyURI, u.Scheme)
	}
	return p, nil
}
