// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bitwise-media-group/ktiro/internal/crypto"
)

// newKeyring wires a crypto.Keyring onto the real tables through CryptoKeys, with fakekms KEKs per tenant.
func newKeyring(t *testing.T, tenants ...Tenant) *crypto.Keyring {
	t.Helper()
	return newKeyringAt(t, time.Now, tenants...)
}

// newKeyringAt is newKeyring with the keyring's clock, so a test can age keys without waiting.
func newKeyringAt(t *testing.T, now func() time.Time, tenants ...Tenant) *crypto.Keyring {
	t.Helper()
	keks := crypto.TenantKEKMap{}
	for _, tn := range tenants {
		uri, err := crypto.NewFakeKEKURI()
		if err != nil {
			t.Fatal(err)
		}
		keks[tn.ID.String()] = uri
	}
	ck := testDB.CryptoKeys()
	kr, err := crypto.NewKeyring(crypto.Config{
		KEKs: crypto.FakeKMS{}, Keys: ck, Tenants: keks, Shredded: ck, CacheTTL: time.Minute, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

func profileAAD(tn Tenant, subjectID string) crypto.AAD {
	return crypto.AAD{
		TenantID: tn.ID.String(), SubjectID: subjectID, Table: "subjects", Column: "profile_ciphertext", PK: subjectID,
	}
}

// TestEncryptedProfileRoundTrips is M3's done-when, end to end on PostgreSQL: the profile column round-trips through
// the keyring and the table, a swapped AAD fails, and a shredded subject can be neither read nor re-keyed.
func TestEncryptedProfileRoundTrips(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	a, b := newTenant(t, "crypto-a"), newTenant(t, "crypto-b")
	kr := newKeyring(t, a, b)
	subject := newSubject(t, a)
	other := newSubject(t, a)

	plain := []byte(`{"name":"Ada","email":"ada@example.com"}`)
	ct, err := kr.Encrypt(ctx, profileAAD(a, subject), plain)
	if err != nil {
		t.Fatal(err)
	}
	if err := testDB.Subjects().UpdateProfile(ctx, a.ID, subject, ct); err != nil {
		t.Fatal(err)
	}
	stored, err := testDB.Subjects().Get(ctx, a.ID, subject)
	if err != nil {
		t.Fatal(err)
	}
	got, err := kr.Decrypt(ctx, profileAAD(a, subject), stored.ProfileCiphertext)
	if err != nil {
		t.Fatalf("decrypting the stored profile: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip: got %q, want %q", got, plain)
	}

	t.Run("swapped AAD fails", func(t *testing.T) {
		swapTenant, swapColumn, swapPK := profileAAD(a, subject), profileAAD(a, subject), profileAAD(a, subject)
		swapTenant.TenantID = b.ID.String()
		swapColumn.Column = "other"
		swapPK.PK = other
		swaps := map[string]crypto.AAD{
			"subject": profileAAD(a, other),
			"tenant":  swapTenant,
			"column":  swapColumn,
			"pk":      swapPK,
		}
		for name, aad := range swaps {
			if _, err := kr.Decrypt(ctx, aad, stored.ProfileCiphertext); err == nil {
				t.Errorf("%s swap decrypted", name)
			}
		}
	})

	t.Run("the key row is wrapped, never plaintext", func(t *testing.T) {
		k, err := testDB.SubjectKeys().Get(ctx, a.ID, subject)
		if err != nil {
			t.Fatal(err)
		}
		if len(k.Keyset) == 0 || bytes.Contains(k.Keyset, plain) {
			t.Fatal("subject_keys.keyset is empty or holds plaintext")
		}
	})

	t.Run("shredded subject cannot be read or re-keyed", func(t *testing.T) {
		if err := testDB.Subjects().MarkShredded(ctx, a.ID, subject); err != nil {
			t.Fatal(err)
		}
		if err := kr.Shred(ctx, a.ID.String(), subject); err != nil {
			t.Fatal(err)
		}
		if _, err := kr.Decrypt(ctx, profileAAD(a, subject), ct); err == nil {
			t.Fatal("decrypt after shred succeeded")
		}
		_, err := kr.Encrypt(ctx, profileAAD(a, subject), plain)
		if !errors.Is(err, crypto.ErrShredded) {
			t.Fatalf("encrypt after shred: got %v, want ErrShredded", err)
		}
		if _, err := testDB.SubjectKeys().Get(ctx, a.ID, subject); !errors.Is(err, ErrNotFound) {
			t.Fatalf("key row after shred: got %v, want ErrNotFound", err)
		}
	})
}

// TestCryptoKeysJobs runs the keyring's rewrap and rotate jobs against the real tables.
func TestCryptoKeysJobs(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "crypto-jobs")
	// The keyring's clock runs an hour ahead, so a key made now is already old enough to rotate.
	kr := newKeyringAt(t, func() time.Time { return time.Now().Add(time.Hour) }, tn)
	subject := newSubject(t, tn)
	aad := profileAAD(tn, subject)
	ct, err := kr.Encrypt(ctx, aad, []byte("before"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := testDB.SubjectKeys().Get(ctx, tn.ID, subject)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := kr.Rotate(ctx, tn.ID.String(), 0); err != nil || n != 1 {
		t.Fatalf("rotate: rotated %d, %v; want 1", n, err)
	}
	after, err := testDB.SubjectKeys().Get(ctx, tn.ID, subject)
	if err != nil {
		t.Fatal(err)
	}
	if after.RotatedAt == nil || bytes.Equal(after.Keyset, before.Keyset) {
		t.Fatal("rotate left the stored keyset unchanged")
	}
	if _, err := kr.Rewrap(ctx, tn.ID.String()); err != nil {
		t.Fatalf("rewrap: %v", err)
	}
	kr.Evict(tn.ID.String(), subject)
	if got, err := kr.Decrypt(ctx, aad, ct); err != nil || string(got) != "before" {
		t.Fatalf("decrypting a pre-rotation ciphertext: %q, %v", got, err)
	}
}

func TestMapKeyErr(t *testing.T) {
	cases := []struct {
		in   error
		want error
	}{
		{ErrNotFound, crypto.ErrKeyNotFound},
		{ErrShredded, crypto.ErrKeyNotFound},
		{ErrAlreadyExists, crypto.ErrKeyExists},
	}
	for _, c := range cases {
		got := mapKeyErr(c.in)
		if !errors.Is(got, c.want) || !errors.Is(got, c.in) {
			t.Errorf("mapKeyErr(%v) = %v; want both %v and the original", c.in, got, c.want)
		}
	}
	if mapKeyErr(nil) != nil {
		t.Error("mapKeyErr(nil) != nil")
	}
	if _, err := parseTenant("not-a-uuid"); err == nil {
		t.Error("parseTenant accepted a bad id")
	}
}
