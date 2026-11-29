// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"

	kms "cloud.google.com/go/kms/apiv1"
	"cloud.google.com/go/kms/apiv1/kmspb"
	"github.com/aws/aws-sdk-go-v2/config"
	awskms "github.com/aws/aws-sdk-go-v2/service/kms"
	awstypes "github.com/aws/aws-sdk-go-v2/service/kms/types"
	"github.com/sigstore/sigstore/pkg/cryptoutils"
	"google.golang.org/api/iterator"
)

// KMS key URI schemes, as cosign and patchy-publish's signing-kms-key take
// them and the verify-ktiro-signature policy writes them.
const (
	// GCPKMSScheme is gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>[/versions/<v>].
	GCPKMSScheme = "gcpkms://"
	// AWSKMSScheme is awskms:///<key id, ARN or alias>, or with an endpoint
	// host between the slashes.
	AWSKMSScheme = "awskms://"
)

// LoadPublicKey loads the public half of the key ref names: a gcpkms:// or
// awskms:// KMS key, read with the ambient cloud credentials, or a PEM file
// such as cosign.pub or the keyed clusters' cosign-pub Secret.
func LoadPublicKey(ctx context.Context, ref string) (crypto.PublicKey, error) {
	if strings.HasPrefix(ref, GCPKMSScheme) || strings.HasPrefix(ref, AWSKMSScheme) {
		b, err := openKMS(ctx, ref)
		if err != nil {
			return nil, err
		}
		defer func() { _ = b.close() }()
		return b.publicKey(), nil
	}
	if strings.Contains(ref, "://") {
		return nil, fmt.Errorf("key %s: unsupported scheme (want gcpkms://, awskms:// or a PEM file)", ref)
	}
	data, err := os.ReadFile(ref)
	if err != nil {
		return nil, fmt.Errorf("key: %w", err)
	}
	pub, err := cryptoutils.UnmarshalPEMToPublicKey(data)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", ref, err)
	}
	return pub, nil
}

// openKMS opens the KMS key uri names and reads its public half.
func openKMS(ctx context.Context, uri string) (kmsBackend, error) {
	switch {
	case strings.HasPrefix(uri, GCPKMSScheme):
		return openGCPKMS(ctx, strings.TrimPrefix(uri, GCPKMSScheme))
	case strings.HasPrefix(uri, AWSKMSScheme):
		return openAWSKMS(ctx, strings.TrimPrefix(uri, AWSKMSScheme))
	}
	return nil, fmt.Errorf("key %s: not a KMS key (want gcpkms:// or awskms://)", uri)
}

// gcpKMS is one Cloud KMS key version.
type gcpKMS struct {
	client  *kms.KeyManagementClient
	version string
	pub     crypto.PublicKey
}

// openGCPKMS opens a key version. Without a version it takes the newest
// enabled one, as cosign's gcpkms signer does.
func openGCPKMS(ctx context.Context, name string) (*gcpKMS, error) {
	name = strings.Replace(name, "/versions/", "/cryptoKeyVersions/", 1)
	c, err := kms.NewKeyManagementClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("cloud kms: %w", err)
	}
	if !strings.Contains(name, "/cryptoKeyVersions/") {
		if name, err = newestGCPVersion(ctx, c, name); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	resp, err := c.GetPublicKey(ctx, &kmspb.GetPublicKeyRequest{Name: name})
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("cloud kms %s: %w", name, err)
	}
	pub, err := cryptoutils.UnmarshalPEMToPublicKey([]byte(resp.GetPem()))
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("cloud kms %s: %w", name, err)
	}
	return &gcpKMS{client: c, version: name, pub: pub}, nil
}

func (g *gcpKMS) publicKey() crypto.PublicKey { return g.pub }

func (g *gcpKMS) close() error { return g.client.Close() }

// signDigest has Cloud KMS sign a digest.
func (g *gcpKMS) signDigest(ctx context.Context, digest []byte, h crypto.Hash) ([]byte, error) {
	d := &kmspb.Digest{}
	switch h {
	case crypto.SHA256:
		d.Digest = &kmspb.Digest_Sha256{Sha256: digest}
	case crypto.SHA384:
		d.Digest = &kmspb.Digest_Sha384{Sha384: digest}
	case crypto.SHA512:
		d.Digest = &kmspb.Digest_Sha512{Sha512: digest}
	default:
		return nil, fmt.Errorf("cloud kms: unsupported digest %s", h)
	}
	resp, err := g.client.AsymmetricSign(ctx, &kmspb.AsymmetricSignRequest{Name: g.version, Digest: d})
	if err != nil {
		return nil, fmt.Errorf("cloud kms %s: %w", g.version, err)
	}
	return resp.GetSignature(), nil
}

// newestGCPVersion names key's most recently created enabled version.
func newestGCPVersion(ctx context.Context, c *kms.KeyManagementClient, key string) (string, error) {
	it := c.ListCryptoKeyVersions(ctx, &kmspb.ListCryptoKeyVersionsRequest{Parent: key, Filter: "state=ENABLED"})
	var newest *kmspb.CryptoKeyVersion
	for {
		v, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("cloud kms %s: %w", key, err)
		}
		if newest == nil || v.GetCreateTime().AsTime().After(newest.GetCreateTime().AsTime()) {
			newest = v
		}
	}
	if newest == nil {
		return "", fmt.Errorf("cloud kms %s: no enabled key version", key)
	}
	return newest.GetName(), nil
}

// awsKMS is one AWS KMS key.
type awsKMS struct {
	client *awskms.Client
	key    string
	pub    crypto.PublicKey
}

// openAWSKMS opens a key. The URI's host, when present, is an endpoint for
// cosign; the key is the path after it.
func openAWSKMS(ctx context.Context, rest string) (*awsKMS, error) {
	_, key, ok := strings.Cut(rest, "/")
	if !ok || key == "" {
		return nil, fmt.Errorf("aws kms key %s%s: want awskms:///<key>", AWSKMSScheme, rest)
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("aws kms: %w", err)
	}
	c := awskms.NewFromConfig(cfg)
	resp, err := c.GetPublicKey(ctx, &awskms.GetPublicKeyInput{KeyId: &key})
	if err != nil {
		return nil, fmt.Errorf("aws kms %s: %w", key, err)
	}
	pub, err := x509.ParsePKIXPublicKey(resp.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("aws kms %s: %w", key, err)
	}
	return &awsKMS{client: c, key: key, pub: pub}, nil
}

func (a *awsKMS) publicKey() crypto.PublicKey { return a.pub }

func (a *awsKMS) close() error { return nil }

// signDigest has AWS KMS sign a digest.
func (a *awsKMS) signDigest(ctx context.Context, digest []byte, h crypto.Hash) ([]byte, error) {
	alg, err := awsAlgorithm(a.pub, h)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Sign(ctx, &awskms.SignInput{
		KeyId: &a.key, Message: digest, MessageType: awstypes.MessageTypeDigest, SigningAlgorithm: alg,
	})
	if err != nil {
		return nil, fmt.Errorf("aws kms %s: %w", a.key, err)
	}
	return resp.Signature, nil
}

// awsAlgorithm is the AWS signing algorithm for a key and digest.
func awsAlgorithm(pub crypto.PublicKey, h crypto.Hash) (awstypes.SigningAlgorithmSpec, error) {
	ec := map[crypto.Hash]awstypes.SigningAlgorithmSpec{
		crypto.SHA256: awstypes.SigningAlgorithmSpecEcdsaSha256,
		crypto.SHA384: awstypes.SigningAlgorithmSpecEcdsaSha384,
		crypto.SHA512: awstypes.SigningAlgorithmSpecEcdsaSha512,
	}
	pkcs1 := map[crypto.Hash]awstypes.SigningAlgorithmSpec{
		crypto.SHA256: awstypes.SigningAlgorithmSpecRsassaPkcs1V15Sha256,
		crypto.SHA384: awstypes.SigningAlgorithmSpecRsassaPkcs1V15Sha384,
		crypto.SHA512: awstypes.SigningAlgorithmSpecRsassaPkcs1V15Sha512,
	}
	var table map[crypto.Hash]awstypes.SigningAlgorithmSpec
	switch pub.(type) {
	case *ecdsa.PublicKey:
		table = ec
	case *rsa.PublicKey:
		table = pkcs1
	}
	if alg, ok := table[h]; ok {
		return alg, nil
	}
	return "", fmt.Errorf("aws kms: unsupported key %T with digest %s", pub, h)
}
