// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"fmt"
	"strings"

	"github.com/tink-crypto/tink-go/v2/testing/fakekms"
	"github.com/tink-crypto/tink-go/v2/tink"
)

// FakeKMS is a KEKProvider for tests and local development. Its key URIs
// carry the key material itself (fakekms://<base64url keyset>), so it needs
// no service and no credentials, and must never hold real data.
type FakeKMS struct{}

var _ KEKProvider = FakeKMS{}

// KEK implements KEKProvider for fakekms:// and fake-kms:// URIs.
func (FakeKMS) KEK(_ context.Context, keyURI string) (tink.AEAD, error) {
	u, err := parseScheme(keyURI, SchemeFakeKMS)
	if err != nil {
		return nil, err
	}
	a, err := fakekms.NewAEAD(u.Tink)
	if err != nil {
		return nil, fmt.Errorf("crypto: fakekms: %w", err)
	}
	return a, nil
}

// NewFakeKEKURI returns a fresh, random fakekms:// KEK URI.
func NewFakeKEKURI() (string, error) {
	u, err := fakekms.NewKeyURI()
	if err != nil {
		return "", fmt.Errorf("crypto: fakekms: %w", err)
	}
	return SchemeFakeKMS + "://" + strings.TrimPrefix(u, tinkFakePrefix), nil
}
