// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"net"
	"strings"
	"sync"
	"testing"

	"cloud.google.com/go/kms/apiv1/kmspb"
	awskmssdk "github.com/aws/aws-sdk-go-v2/service/kms"
	"github.com/tink-crypto/tink-go-awskms/v3/integration/awskms"
	"github.com/tink-crypto/tink-go/v2/aead"
	"github.com/tink-crypto/tink-go/v2/keyset"
	"github.com/tink-crypto/tink-go/v2/tink"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func newTestAEAD(t *testing.T) tink.AEAD {
	t.Helper()
	h, err := keyset.NewHandle(aead.AES256GCMKeyTemplate())
	if err != nil {
		t.Fatal(err)
	}
	a, err := aead.New(h)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// fakeAWSKMS is an awskms.KMSAPI holding one local key per key id.
type fakeAWSKMS struct {
	region string
	key    tink.AEAD
}

func (f *fakeAWSKMS) ad(keyID string, ec map[string]string) []byte {
	return []byte(keyID + "|" + ec["associatedData"])
}

func (f *fakeAWSKMS) Encrypt(
	_ context.Context, in *awskmssdk.EncryptInput, _ ...func(*awskmssdk.Options),
) (*awskmssdk.EncryptOutput, error) {
	ct, err := f.key.Encrypt(in.Plaintext, f.ad(*in.KeyId, in.EncryptionContext))
	return &awskmssdk.EncryptOutput{CiphertextBlob: ct, KeyId: in.KeyId}, err
}

func (f *fakeAWSKMS) Decrypt(
	_ context.Context, in *awskmssdk.DecryptInput, _ ...func(*awskmssdk.Options),
) (*awskmssdk.DecryptOutput, error) {
	pt, err := f.key.Decrypt(in.CiphertextBlob, f.ad(*in.KeyId, in.EncryptionContext))
	return &awskmssdk.DecryptOutput{Plaintext: pt, KeyId: in.KeyId}, err
}

func TestAWSKMS(t *testing.T) {
	ctx := context.Background()
	regions := map[string]*fakeAWSKMS{}
	p := &AWSKMS{NewKMS: func(_ context.Context, region string) (awskms.KMSAPI, error) {
		if _, ok := regions[region]; ok {
			t.Errorf("region %s client made twice", region)
		}
		regions[region] = &fakeAWSKMS{region: region, key: newTestAEAD(t)}
		return regions[region], nil
	}}

	euAlias := "awskms://alias/ktiro-tenant-a?region=eu-west-2"
	euARN := "awskms:///arn:aws:kms:eu-west-2:111122223333:alias/ktiro-tenant-a"
	usKey := "awskms://1234abcd?region=us-east-1"
	for _, uri := range []string{euAlias, euARN, usKey} {
		kek, err := p.KEK(ctx, uri)
		if err != nil {
			t.Fatalf("KEK(%q) = %v", uri, err)
		}
		ct, err := kek.Encrypt([]byte("dek"), []byte("ad"))
		if err != nil {
			t.Fatalf("Encrypt via %q = %v", uri, err)
		}
		if pt, err := kek.Decrypt(ct, []byte("ad")); err != nil || string(pt) != "dek" {
			t.Fatalf("Decrypt via %q = %q, %v", uri, pt, err)
		}
		if _, err := kek.Decrypt(ct, []byte("other")); err == nil {
			t.Errorf("Decrypt via %q ignored the associated data", uri)
		}
	}
	if len(regions) != 2 || regions["eu-west-2"] == nil || regions["us-east-1"] == nil {
		t.Errorf("clients made for %v, want eu-west-2 and us-east-1", regions)
	}
	if _, err := p.KEK(ctx, "fakekms://abc"); !errors.Is(err, ErrUnsupportedKeyURI) {
		t.Errorf("AWSKMS opened a fakekms key: %v", err)
	}
}

// fakeCloudKMS is an in-process Cloud KMS: each crypto key has numbered
// versions, the last one primary, each a local AEAD.
type fakeCloudKMS struct {
	kmspb.UnimplementedKeyManagementServiceServer
	t *testing.T

	mu       sync.Mutex
	versions map[string][]tink.AEAD
	// corrupt makes responses fail Cloud KMS's integrity checks, as if damaged in transit.
	corrupt string
}

// Corruptions corrupt can name.
const (
	corruptRequest    = "request"    // Encrypt reports the request's checksums unverified
	corruptCiphertext = "ciphertext" // Encrypt returns a ciphertext checksum that does not match
	corruptName       = "name"       // Encrypt reports another key
	corruptPlaintext  = "plaintext"  // Decrypt returns a plaintext checksum that does not match
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func crc(b []byte) *wrapperspb.Int64Value {
	return wrapperspb.Int64(int64(crc32.Checksum(b, castagnoli)))
}

func (f *fakeCloudKMS) rotate(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.versions[name] = append(f.versions[name], newTestAEAD(f.t))
}

func (f *fakeCloudKMS) GetCryptoKey(_ context.Context, req *kmspb.GetCryptoKeyRequest) (*kmspb.CryptoKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vs := f.versions[req.GetName()]
	if len(vs) == 0 {
		return nil, status.Error(codes.NotFound, req.GetName())
	}
	return &kmspb.CryptoKey{
		Name:    req.GetName(),
		Primary: &kmspb.CryptoKeyVersion{Name: fmt.Sprintf("%s/cryptoKeyVersions/%d", req.GetName(), len(vs))},
	}, nil
}

func (f *fakeCloudKMS) Encrypt(_ context.Context, req *kmspb.EncryptRequest) (*kmspb.EncryptResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vs := f.versions[req.GetName()]
	if len(vs) == 0 {
		return nil, status.Error(codes.NotFound, req.GetName())
	}
	ct, err := vs[len(vs)-1].Encrypt(req.GetPlaintext(), req.GetAdditionalAuthenticatedData())
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	ct = append([]byte{byte(len(vs))}, ct...)
	resp := &kmspb.EncryptResponse{
		Name:                    fmt.Sprintf("%s/cryptoKeyVersions/%d", req.GetName(), len(vs)),
		Ciphertext:              ct,
		CiphertextCrc32C:        crc(ct),
		VerifiedPlaintextCrc32C: true,
		VerifiedAdditionalAuthenticatedDataCrc32C: true,
	}
	switch f.corrupt {
	case corruptRequest:
		resp.VerifiedPlaintextCrc32C = false
	case corruptCiphertext:
		resp.CiphertextCrc32C = crc(append(ct, 0))
	case corruptName:
		resp.Name = "projects/p/locations/l/keyRings/r/cryptoKeys/other/cryptoKeyVersions/1"
	}
	return resp, nil
}

func (f *fakeCloudKMS) Decrypt(_ context.Context, req *kmspb.DecryptRequest) (*kmspb.DecryptResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vs, ct := f.versions[req.GetName()], req.GetCiphertext()
	if len(ct) == 0 || int(ct[0]) < 1 || int(ct[0]) > len(vs) {
		return nil, status.Error(codes.InvalidArgument, "bad ciphertext")
	}
	pt, err := vs[ct[0]-1].Decrypt(ct[1:], req.GetAdditionalAuthenticatedData())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if f.corrupt == corruptPlaintext {
		return &kmspb.DecryptResponse{Plaintext: pt, PlaintextCrc32C: crc(append(pt, 0))}, nil
	}
	return &kmspb.DecryptResponse{Plaintext: pt, PlaintextCrc32C: crc(pt)}, nil
}

// newFakeGCPKMS serves a fakeCloudKMS over an in-memory listener and
// returns a GCPKMS connected to it.
func newFakeGCPKMS(t *testing.T, keys ...string) (*GCPKMS, *fakeCloudKMS) {
	t.Helper()
	fake := &fakeCloudKMS{t: t, versions: map[string][]tink.AEAD{}}
	for _, k := range keys {
		fake.rotate(k)
	}
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	kmspb.RegisterKeyManagementServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewGCPKMS(context.Background(), option.WithGRPCConn(conn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, fake
}

func TestGCPKMS(t *testing.T) {
	ctx := context.Background()
	const name = "projects/p/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-a"
	p, fake := newFakeGCPKMS(t, name)

	kek, err := p.KEK(ctx, "gcpkms://"+name)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := kek.Encrypt([]byte("dek"), []byte("ad"))
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := kek.Decrypt(ct, []byte("ad")); err != nil || !bytes.Equal(pt, []byte("dek")) {
		t.Fatalf("Decrypt = %q, %v", pt, err)
	}

	v1, err := p.KEKVersion(ctx, "gcpkms://"+name)
	if err != nil || !strings.HasSuffix(v1, "/cryptoKeyVersions/1") {
		t.Fatalf("KEKVersion = %q, %v; want version 1", v1, err)
	}
	fake.rotate(name)
	v2, err := p.KEKVersion(ctx, "gcpkms://"+name)
	if err != nil || v2 != name+"/cryptoKeyVersions/2" {
		t.Fatalf("KEKVersion after rotation = %q, %v; want version 2", v2, err)
	}
	// A version-1 ciphertext still decrypts after the KMS rotated.
	if _, err := kek.Decrypt(ct, []byte("ad")); err != nil {
		t.Fatalf("Decrypt after rotation = %v", err)
	}
	if _, err := p.KEKVersion(ctx, "gcpkms://projects/p/locations/l/keyRings/ktiro/cryptoKeys/missing"); err == nil {
		t.Error("KEKVersion of a missing key succeeded")
	}
	if _, err := p.KEK(ctx, "awskms://alias/a?region=eu-west-2"); !errors.Is(err, ErrUnsupportedKeyURI) {
		t.Errorf("GCPKMS opened an awskms key: %v", err)
	}
}

// TestGCPKMSIntegrity checks the KEK refuses every response Cloud KMS's
// data-integrity guidance says to distrust.
func TestGCPKMSIntegrity(t *testing.T) {
	const name = "projects/p/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-a"
	for _, corrupt := range []string{corruptRequest, corruptCiphertext, corruptName, corruptPlaintext} {
		t.Run(corrupt, func(t *testing.T) {
			p, fake := newFakeGCPKMS(t, name)
			kek, err := p.KEK(context.Background(), "gcpkms://"+name)
			if err != nil {
				t.Fatal(err)
			}
			ct, err := kek.Encrypt([]byte("dek"), []byte("ad"))
			if err != nil {
				t.Fatal(err)
			}
			fake.mu.Lock()
			fake.corrupt = corrupt
			fake.mu.Unlock()
			if corrupt == corruptPlaintext {
				_, err = kek.Decrypt(ct, []byte("ad"))
			} else {
				_, err = kek.Encrypt([]byte("dek"), []byte("ad"))
			}
			if !errors.Is(err, errKMSIntegrity) {
				t.Fatalf("got %v, want errKMSIntegrity", err)
			}
		})
	}
}
