// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/tink-crypto/tink-go/v2/tink"
	"google.golang.org/api/option"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// GCPKMS is the Cloud KMS KEKProvider. It authenticates with Application
// Default Credentials, which on GKE are the pod's Workload Identity; it never
// reads a key file.
//
// KEK returns a tink.AEAD that calls Cloud KMS Encrypt and Decrypt on the key
// directly, with the CRC32C integrity checks Cloud KMS documents (the same
// ones tink-go-gcpkms performs). Its ciphertexts are the raw Cloud KMS
// ciphertexts, as tink-go-gcpkms's are, so keysets wrapped by either decrypt
// with the other. ktiro does not depend on tink-go-gcpkms: its tests import a
// genproto package newer genproto releases no longer ship.
//
// It also implements KEKVersioner: the version is the crypto key's primary
// CryptoKeyVersion resource name, read with GetCryptoKey. That call needs
// cloudkms.cryptoKeys.get on the key (roles/cloudkms.viewer, which
// ktiro-app-manifests' modules/google grants on each tenant key alongside
// roles/cloudkms.cryptoKeyEncrypterDecrypter).
type GCPKMS struct {
	kms *kms.KeyManagementClient
}

var (
	_ KEKProvider  = (*GCPKMS)(nil)
	_ KEKVersioner = (*GCPKMS)(nil)
)

// NewGCPKMS dials Cloud KMS over gRPC. opts are for tests and endpoint
// overrides; production passes none and gets ADC.
func NewGCPKMS(ctx context.Context, opts ...option.ClientOption) (*GCPKMS, error) {
	k, err := kms.NewKeyManagementClient(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("crypto: gcpkms: %w", err)
	}
	return &GCPKMS{kms: k}, nil
}

// KEK implements KEKProvider for gcpkms:// and gcp-kms:// URIs.
func (p *GCPKMS) KEK(_ context.Context, keyURI string) (tink.AEAD, error) {
	u, err := parseScheme(keyURI, SchemeGCPKMS)
	if err != nil {
		return nil, err
	}
	return &gcpKMSAEAD{client: p.kms, name: strings.TrimPrefix(u.Tink, tinkGCPPrefix)}, nil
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

// Close releases the gRPC client.
func (p *GCPKMS) Close() error {
	return p.kms.Close()
}

// gcpKMSAEAD is a tink.AEAD over one Cloud KMS symmetric key. tink.AEAD takes
// no context, so calls use context.Background(), as tink-go-gcpkms does.
type gcpKMSAEAD struct {
	client *kms.KeyManagementClient
	name   string // projects/…/cryptoKeys/<k>
}

var _ tink.AEAD = (*gcpKMSAEAD)(nil)

// crc32c is Cloud KMS's integrity checksum: CRC32C (Castagnoli).
func crc32c(b []byte) *wrapperspb.Int64Value {
	return wrapperspb.Int64(int64(crc32.Checksum(b, crc32.MakeTable(crc32.Castagnoli))))
}

// errKMSIntegrity reports a request or response that did not survive transit
// intact, per Cloud KMS's data-integrity guidance.
var errKMSIntegrity = errors.New("crypto: gcpkms: integrity check failed")

// Encrypt implements tink.AEAD with Cloud KMS Encrypt.
func (a *gcpKMSAEAD) Encrypt(plaintext, associatedData []byte) ([]byte, error) {
	resp, err := a.client.Encrypt(context.Background(), &kmspb.EncryptRequest{
		Name:                              a.name,
		Plaintext:                         plaintext,
		PlaintextCrc32C:                   crc32c(plaintext),
		AdditionalAuthenticatedData:       associatedData,
		AdditionalAuthenticatedDataCrc32C: crc32c(associatedData),
	})
	if err != nil {
		return nil, fmt.Errorf("crypto: gcpkms: encrypt with %s: %w", a.name, err)
	}
	switch {
	case !strings.HasPrefix(resp.GetName(), a.name):
		return nil, fmt.Errorf("%w: encrypted with %q, not %q", errKMSIntegrity, resp.GetName(), a.name)
	case !resp.GetVerifiedPlaintextCrc32C(), !resp.GetVerifiedAdditionalAuthenticatedDataCrc32C():
		return nil, fmt.Errorf("%w: the request was corrupted in transit", errKMSIntegrity)
	case resp.GetCiphertextCrc32C().GetValue() != crc32c(resp.GetCiphertext()).GetValue():
		return nil, fmt.Errorf("%w: the ciphertext was corrupted in transit", errKMSIntegrity)
	}
	return resp.GetCiphertext(), nil
}

// Decrypt implements tink.AEAD with Cloud KMS Decrypt.
func (a *gcpKMSAEAD) Decrypt(ciphertext, associatedData []byte) ([]byte, error) {
	resp, err := a.client.Decrypt(context.Background(), &kmspb.DecryptRequest{
		Name:                              a.name,
		Ciphertext:                        ciphertext,
		CiphertextCrc32C:                  crc32c(ciphertext),
		AdditionalAuthenticatedData:       associatedData,
		AdditionalAuthenticatedDataCrc32C: crc32c(associatedData),
	})
	if err != nil {
		return nil, fmt.Errorf("crypto: gcpkms: decrypt with %s: %w", a.name, err)
	}
	if resp.GetPlaintextCrc32C().GetValue() != crc32c(resp.GetPlaintext()).GetValue() {
		return nil, fmt.Errorf("%w: the plaintext was corrupted in transit", errKMSIntegrity)
	}
	return resp.GetPlaintext(), nil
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
