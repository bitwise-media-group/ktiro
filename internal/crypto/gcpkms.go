// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"errors"
	"fmt"
	"strings"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/tink-crypto/tink-go-gcpkms/v2/integration/gcpkms"
	"github.com/tink-crypto/tink-go/v2/tink"
	"google.golang.org/api/option"
)

// GCPKMS is the Cloud KMS KEKProvider. It authenticates with Application
// Default Credentials, which on GKE are the pod's Workload Identity; it never
// reads a key file.
//
// It also implements KEKVersioner: the version is the crypto key's primary
// CryptoKeyVersion resource name, read with GetCryptoKey. That call needs
// cloudkms.cryptoKeys.get on the key (roles/cloudkms.viewer, which
// modules/google grants on each tenant key alongside
// roles/cloudkms.cryptoKeyEncrypterDecrypter).
type GCPKMS struct {
	tink *gcpkms.Client
	kms  *kms.KeyManagementClient
}

var (
	_ KEKProvider  = (*GCPKMS)(nil)
	_ KEKVersioner = (*GCPKMS)(nil)
)

// NewGCPKMS dials Cloud KMS over gRPC. opts are for tests and endpoint
// overrides; production passes none and gets ADC.
func NewGCPKMS(ctx context.Context, opts ...option.ClientOption) (*GCPKMS, error) {
	t, err := gcpkms.NewClient(ctx, tinkGCPPrefix,
		gcpkms.WithTransport(gcpkms.TransportGRPC), gcpkms.WithGoogleAPIClientOptions(opts...))
	if err != nil {
		return nil, fmt.Errorf("crypto: gcpkms: %w", err)
	}
	k, err := kms.NewKeyManagementClient(ctx, opts...)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("crypto: gcpkms: %w", err), t.Close())
	}
	return &GCPKMS{tink: t, kms: k}, nil
}

// KEK implements KEKProvider for gcpkms:// and gcp-kms:// URIs.
func (p *GCPKMS) KEK(_ context.Context, keyURI string) (tink.AEAD, error) {
	u, err := parseScheme(keyURI, SchemeGCPKMS)
	if err != nil {
		return nil, err
	}
	a, err := p.tink.GetAEAD(u.Tink)
	if err != nil {
		return nil, fmt.Errorf("crypto: gcpkms: %w", err)
	}
	return a, nil
}

// KEKVersion implements KEKVersioner: the name of the key's primary version,
// projects/…/cryptoKeys/<k>/cryptoKeyVersions/<n>.
func (p *GCPKMS) KEKVersion(ctx context.Context, keyURI string) (string, error) {
	u, err := parseScheme(keyURI, SchemeGCPKMS)
	if err != nil {
		return "", err
	}
	key, err := p.kms.GetCryptoKey(ctx, &kmspb.GetCryptoKeyRequest{Name: strings.TrimPrefix(u.Tink, tinkGCPPrefix)})
	if err != nil {
		return "", fmt.Errorf("crypto: gcpkms: get %s: %w", u.Tink, err)
	}
	if key.GetPrimary().GetName() == "" {
		return "", fmt.Errorf("crypto: gcpkms: %s has no primary version", u.Tink)
	}
	return key.GetPrimary().GetName(), nil
}

// Close releases both gRPC clients.
func (p *GCPKMS) Close() error {
	return errors.Join(p.tink.Close(), p.kms.Close())
}

// parseScheme parses keyURI and insists on one scheme.
func parseScheme(keyURI, scheme string) (KeyURI, error) {
	u, err := ParseKeyURI(keyURI)
	if err != nil {
		return KeyURI{}, err
	}
	if u.Scheme != scheme {
		return KeyURI{}, fmt.Errorf("%w: the %s provider cannot open %s keys", ErrUnsupportedKeyURI, scheme, u.Scheme)
	}
	return u, nil
}
