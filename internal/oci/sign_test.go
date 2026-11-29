// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package oci

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/sigstore/sigstore-go/pkg/bundle"
)

// localKMS is a KMS key held in memory.
type localKMS struct {
	key    crypto.Signer
	hashes []crypto.Hash // what it was asked to sign with
}

func (l *localKMS) publicKey() crypto.PublicKey { return l.key.Public() }

func (l *localKMS) signDigest(_ context.Context, d []byte, h crypto.Hash) ([]byte, error) {
	l.hashes = append(l.hashes, h)
	return l.key.Sign(rand.Reader, d, h)
}

func (*localKMS) close() error { return nil }

func TestKMSKeypair(t *testing.T) {
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rsa2048, _ := rsa.GenerateKey(rand.Reader, 2048)
	tests := []struct {
		name     string
		key      crypto.Signer
		wantHash crypto.Hash
	}{
		{"ecdsa p-256", p256, crypto.SHA256},
		{"ecdsa p-384", p384, crypto.SHA384},
		{"rsa 2048", rsa2048, crypto.SHA256},
	}
	subject := ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.FromString("x"), Size: 1}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := &localKMS{key: tt.key}
			kp, err := newKMSKeypair(backend)
			if err != nil {
				t.Fatal(err)
			}
			b, err := (&KeySigner{Keypair: kp}).Sign(t.Context(), subject)
			if err != nil {
				t.Fatal(err)
			}
			if len(backend.hashes) != 1 || backend.hashes[0] != tt.wantHash {
				t.Errorf("signed with %v, want %v", backend.hashes, tt.wantHash)
			}
			v := &KeyVerifier{PublicKey: tt.key.Public()}
			if _, err := v.Verify(t.Context(), subject, []*bundle.Bundle{b}); err != nil {
				t.Errorf("Verify = %v", err)
			}
			other := ocispec.Descriptor{MediaType: subject.MediaType, Digest: digest.FromString("y"), Size: 1}
			if _, err := v.Verify(t.Context(), other, []*bundle.Bundle{b}); !errors.Is(err, ErrUnverified) {
				t.Errorf("Verify of another digest = %v, want ErrUnverified", err)
			}
		})
	}
}

func TestNewKMSSignerRefuses(t *testing.T) {
	for _, uri := range []string{"cosign.pub", "hashivault://k", "awskms://"} {
		if _, err := NewKMSSigner(t.Context(), uri); err == nil {
			t.Errorf("NewKMSSigner(%q) succeeded", uri)
		}
	}
}

func TestGitHubActionsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer request-token":
			http.Error(w, "bad bearer", http.StatusUnauthorized)
		case r.URL.Query().Get("audience") != SigstoreAudience || r.URL.Query().Get("api-version") != "2.0":
			http.Error(w, "bad query "+r.URL.RawQuery, http.StatusBadRequest)
		default:
			_, _ = w.Write([]byte(`{"value": "id-token"}`))
		}
	}))
	t.Cleanup(srv.Close)
	tests := []struct {
		name, url, bearer, want, wantErr string
	}{
		{"the job's token", srv.URL + "/token?api-version=2.0", "request-token", "id-token", ""},
		{"a refused request", srv.URL + "/token?api-version=2.0", "wrong", "", "401"},
		{"no id-token permission", "", "", "", "id-token: write"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", tt.url)
			t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", tt.bearer)
			got, err := GitHubActionsToken(SigstoreAudience)(t.Context())
			if got != tt.want || (tt.wantErr == "") != (err == nil) ||
				(err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("token = %q, %v; want %q (error %q)", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestKeylessSignerNeedsAToken(t *testing.T) {
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "")
	subject := ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.FromString("x"), Size: 1}
	if _, err := (&KeylessSigner{}).Sign(t.Context(), subject); err == nil ||
		!strings.Contains(err.Error(), "id-token: write") {
		t.Errorf("Sign without a token = %v", err)
	}
}
