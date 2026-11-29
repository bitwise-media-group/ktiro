// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/tink-crypto/tink-go/v2/tink"
)

func TestParseKeyURI(t *testing.T) {
	const gcpName = "projects/p/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-acme"
	const arn = "arn:aws:kms:eu-west-2:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab"
	for uri, want := range map[string]KeyURI{
		"gcpkms://" + gcpName:  {Scheme: SchemeGCPKMS, Tink: "gcp-kms://" + gcpName},
		"gcp-kms://" + gcpName: {Scheme: SchemeGCPKMS, Tink: "gcp-kms://" + gcpName},
		"awskms://alias/ktiro-tenant-acme?region=eu-west-2": {
			Scheme: SchemeAWSKMS, Tink: "aws-kms://alias/ktiro-tenant-acme", Region: "eu-west-2",
		},
		"awskms://1234abcd-12ab-34cd-56ef-1234567890ab?region=us-east-1": {
			Scheme: SchemeAWSKMS, Tink: "aws-kms://1234abcd-12ab-34cd-56ef-1234567890ab", Region: "us-east-1",
		},
		"awskms:///" + arn:                      {Scheme: SchemeAWSKMS, Tink: "aws-kms://" + arn, Region: "eu-west-2"},
		"awskms://" + arn + "?region=eu-west-2": {Scheme: SchemeAWSKMS, Tink: "aws-kms://" + arn, Region: "eu-west-2"},
		"aws-kms://" + arn:                      {Scheme: SchemeAWSKMS, Tink: "aws-kms://" + arn, Region: "eu-west-2"},
		"awskms:///arn:aws:kms:eu-west-2:111122223333:alias/ktiro-tenant-acme": {
			Scheme: SchemeAWSKMS, Tink: "aws-kms://arn:aws:kms:eu-west-2:111122223333:alias/ktiro-tenant-acme",
			Region: "eu-west-2",
		},
		"fakekms://abc":  {Scheme: SchemeFakeKMS, Tink: "fake-kms://abc"},
		"fake-kms://abc": {Scheme: SchemeFakeKMS, Tink: "fake-kms://abc"},
	} {
		got, err := ParseKeyURI(uri)
		if err != nil {
			t.Errorf("ParseKeyURI(%q) = %v", uri, err)
			continue
		}
		if got != want {
			t.Errorf("ParseKeyURI(%q) = %+v, want %+v", uri, got, want)
		}
	}
}

func TestParseKeyURIRejects(t *testing.T) {
	for _, uri := range []string{
		"",
		"projects/p/locations/l/keyRings/r/cryptoKeys/k",
		"hashivault://k",
		"gcpkms://projects/p/locations/l/keyRings/r",
		"gcpkms://projects/p/locations/l/keyRings/r/cryptoKeys/k/cryptoKeyVersions/1",
		"gcpkms://projects/p/locations/l/keyRings/r/cryptoKeys/k?x=1",
		"awskms://alias/k",
		"awskms://alias/k?region=eu-west-2&profile=x",
		"awskms://arn:aws:kms:eu-west-2:111122223333:key/k?region=us-east-1",
		"awskms:///arn:aws:s3:::bucket",
		"awskms://?region=eu-west-2",
		"fakekms://",
	} {
		if _, err := ParseKeyURI(uri); !errors.Is(err, ErrUnsupportedKeyURI) {
			t.Errorf("ParseKeyURI(%q) = %v, want ErrUnsupportedKeyURI", uri, err)
		}
	}
}

// stubKEK is a KEKProvider that records the URI it was asked for.
type stubKEK struct {
	got     string
	version string
}

func (s *stubKEK) KEK(_ context.Context, keyURI string) (tink.AEAD, error) {
	s.got = keyURI
	return nil, nil
}

type stubVersionedKEK struct{ stubKEK }

func (s *stubVersionedKEK) KEKVersion(_ context.Context, keyURI string) (string, error) {
	s.got = keyURI
	return s.version, nil
}

func TestKEKProvidersRoute(t *testing.T) {
	ctx := context.Background()
	gcp := &stubVersionedKEK{stubKEK{version: "v7"}}
	aws := &stubKEK{}
	m := KEKProviders{SchemeGCPKMS: gcp, SchemeAWSKMS: aws}

	gcpURI := "gcpkms://projects/p/locations/l/keyRings/ktiro/cryptoKeys/tenant-a"
	if _, err := m.KEK(ctx, gcpURI); err != nil || gcp.got != gcpURI {
		t.Errorf("KEK(%q) routed to %q, err %v", gcpURI, gcp.got, err)
	}
	if v, err := m.KEKVersion(ctx, gcpURI); err != nil || v != "v7" {
		t.Errorf("KEKVersion(gcp) = %q, %v; want v7", v, err)
	}
	awsURI := "awskms://alias/a?region=eu-west-2"
	if _, err := m.KEK(ctx, awsURI); err != nil || aws.got != awsURI {
		t.Errorf("KEK(%q) routed to %q, err %v", awsURI, aws.got, err)
	}
	if _, err := m.KEKVersion(ctx, awsURI); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("KEKVersion(aws) = %v, want ErrUnsupported", err)
	}
	if _, err := m.KEK(ctx, "fakekms://abc"); !errors.Is(err, ErrUnsupportedKeyURI) {
		t.Errorf("KEK(unconfigured scheme) = %v, want ErrUnsupportedKeyURI", err)
	}
}

func TestFakeKMS(t *testing.T) {
	ctx := context.Background()
	uri, err := NewFakeKEKURI()
	if err != nil {
		t.Fatal(err)
	}
	a, err := FakeKMS{}.KEK(ctx, uri)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := a.Encrypt([]byte("dek"), []byte("ad"))
	if err != nil {
		t.Fatal(err)
	}
	// The same URI opens the same key, in either fake scheme spelling.
	b, err := FakeKMS{}.KEK(ctx, "fake-kms://"+uri[len("fakekms://"):])
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := b.Decrypt(ct, []byte("ad")); err != nil || !bytes.Equal(pt, []byte("dek")) {
		t.Fatalf("Decrypt = %q, %v", pt, err)
	}
	if _, err := (FakeKMS{}).KEK(ctx, "gcpkms://projects/p/locations/l/keyRings/r/cryptoKeys/k"); !errors.Is(
		err, ErrUnsupportedKeyURI) {
		t.Errorf("FakeKMS opened a gcpkms key: %v", err)
	}
}
