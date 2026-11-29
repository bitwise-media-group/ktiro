// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tink-crypto/tink-go/v2/tink"
)

// seed encrypts one email cell for each of n subjects and returns the
// ciphertexts by subject.
func seed(t *testing.T, k *Keyring, tenantID string, n int) map[string][]byte {
	t.Helper()
	cts := map[string][]byte{}
	for i := range n {
		s := fmt.Sprintf("s%02d", i)
		cts[s] = mustEncrypt(t, k, emailAAD(tenantID, s), "mail-"+s)
	}
	return cts
}

// assertAllDecrypt checks every seeded t1 ciphertext decrypts.
func assertAllDecrypt(t *testing.T, k *Keyring, cts map[string][]byte) {
	t.Helper()
	for s, ct := range cts {
		assertDecrypts(t, k, emailAAD("t1", s), ct, "mail-"+s)
	}
}

func TestRewrapOnGenerationChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1", "t2")
	small := func(c *Config) { c.BatchSize = 3 }
	cts := seed(t, f.keyring(small), "t1", 7)
	seed(t, f.keyring(small), "t2", 2)
	before, beforeT2 := f.wrapped("t1", "s00").KEKVersion, f.wrapped("t2", "s00").KEKVersion

	// Nothing to do while the generation is unchanged.
	if n, err := f.keyring(small).Rewrap(ctx, "t1"); n != 0 || err != nil {
		t.Fatalf("Rewrap at the same generation = %d, %v; want 0", n, err)
	}

	f.clock.Advance(time.Hour)
	k := f.keyring(small, func(c *Config) { c.KEKGeneration = "2" })
	n, err := k.Rewrap(ctx, "t1")
	if n != 7 || err != nil {
		t.Fatalf("Rewrap = %d, %v; want 7", n, err)
	}
	for s := range cts {
		wk := f.wrapped("t1", s)
		if wk.KEKVersion == before || !strings.HasPrefix(wk.KEKVersion, "gen/2/") {
			t.Errorf("%s: KEKVersion = %q, want generation 2", s, wk.KEKVersion)
		}
		if !wk.RewrappedAt.Equal(f.clock.Now()) || !wk.RotatedAt.IsZero() {
			t.Errorf("%s: RewrappedAt = %v, RotatedAt = %v", s, wk.RewrappedAt, wk.RotatedAt)
		}
	}
	if wk := f.wrapped("t2", "s00"); wk.KEKVersion != beforeT2 {
		t.Errorf("Rewrap of t1 touched t2: %q", wk.KEKVersion)
	}
	assertAllDecrypt(t, f.keyring(), cts)

	if n, err := k.Rewrap(ctx, "t1"); n != 0 || err != nil {
		t.Errorf("second Rewrap = %d, %v; want 0", n, err)
	}
}

// denyKEK refuses one KEK URI, as a revoked or destroyed key would be.
type denyKEK struct {
	KEKProvider
	mu   sync.Mutex
	deny string
}

func (d *denyKEK) KEK(ctx context.Context, keyURI string) (tink.AEAD, error) {
	d.mu.Lock()
	denied := keyURI == d.deny
	d.mu.Unlock()
	if denied {
		return nil, errors.New("permission denied")
	}
	return d.KEKProvider.KEK(ctx, keyURI)
}

func TestRewrapOnKEKChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	kms := &denyKEK{KEKProvider: FakeKMS{}}
	withKMS := func(c *Config) { c.KEKs = kms }
	cts := seed(t, f.keyring(withKMS), "t1", 4)

	oldURI := f.tenants["t1"]
	f.tenants["t1"] = f.newKEK()
	if n, err := f.keyring(withKMS).Rewrap(ctx, "t1"); n != 4 || err != nil {
		t.Fatalf("Rewrap = %d, %v; want 4", n, err)
	}
	for s := range cts {
		if wk := f.wrapped("t1", s); wk.KEKURI != f.tenants["t1"] {
			t.Errorf("%s still wrapped under %q", s, wk.KEKURI)
		}
	}
	// The old KEK can now go: everything still decrypts without it.
	kms.deny = oldURI
	assertAllDecrypt(t, f.keyring(withKMS), cts)
}

// versionedFake is FakeKMS with a settable KEKVersion, standing in for
// Cloud KMS's primary version.
type versionedFake struct {
	FakeKMS
	mu      sync.Mutex
	version string
	calls   int
}

func (v *versionedFake) set(version string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.version = version
}

func (v *versionedFake) KEKVersion(context.Context, string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.calls++
	return v.version, nil
}

func TestRewrapOnKEKVersionChange(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	kms := &versionedFake{version: "v1"}
	k := f.keyring(func(c *Config) { c.KEKs = kms })
	cts := seed(t, k, "t1", 3)
	if kms.calls != 1 {
		t.Errorf("KEKVersion called %d times for 3 creations, want 1 (cached)", kms.calls)
	}
	if v := f.wrapped("t1", "s00").KEKVersion; v != "v1" {
		t.Fatalf("KEKVersion recorded = %q, want v1", v)
	}

	kms.set("v2") // the KMS rotated its key
	n, err := k.Rewrap(ctx, "t1")
	if n != 3 || err != nil {
		t.Fatalf("Rewrap = %d, %v; want 3 (the job must bypass the version cache)", n, err)
	}
	for s := range cts {
		if v := f.wrapped("t1", s).KEKVersion; v != "v2" {
			t.Errorf("%s: KEKVersion = %q, want v2", s, v)
		}
	}
	assertAllDecrypt(t, f.keyring(func(c *Config) { c.KEKs = kms }), cts)
}

func TestRewrapWithCloudKMS(t *testing.T) {
	ctx := context.Background()
	const name = "projects/p/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-t1"
	p, fake := newFakeGCPKMS(t, name)
	f := newFixture(t)
	f.tenants["t1"] = "gcpkms://" + name
	gcp := func(c *Config) { c.KEKs = KEKProviders{SchemeGCPKMS: p} }
	cts := seed(t, f.keyring(gcp), "t1", 2)
	if v := f.wrapped("t1", "s00").KEKVersion; v != name+"/cryptoKeyVersions/1" {
		t.Fatalf("KEKVersion = %q, want version 1", v)
	}

	fake.rotate(name)
	if n, err := f.keyring(gcp).Rewrap(ctx, "t1"); n != 2 || err != nil {
		t.Fatalf("Rewrap = %d, %v; want 2", n, err)
	}
	if v := f.wrapped("t1", "s01").KEKVersion; v != name+"/cryptoKeyVersions/2" {
		t.Errorf("KEKVersion after rewrap = %q, want version 2", v)
	}
	assertAllDecrypt(t, f.keyring(gcp), cts)
}

// flakyStore fails Update for the subjects in fail.
type flakyStore struct {
	*MemoryKeyStore
	mu   sync.Mutex
	fail map[string]bool
}

func (s *flakyStore) Update(ctx context.Context, key WrappedKey) error {
	s.mu.Lock()
	failing := s.fail[key.SubjectID]
	s.mu.Unlock()
	if failing {
		return errors.New("connection reset")
	}
	return s.MemoryKeyStore.Update(ctx, key)
}

func TestRewrapResumesAfterFailures(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	cts := seed(t, f.keyring(), "t1", 6)
	store := &flakyStore{MemoryKeyStore: f.store, fail: map[string]bool{"s01": true, "s04": true}}
	k := f.keyring(func(c *Config) {
		c.Keys, c.BatchSize, c.KEKGeneration = store, 2, "2"
	})

	n, err := k.Rewrap(ctx, "t1")
	if n != 4 || err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("first Rewrap = %d, %v; want 4 and the failures", n, err)
	}
	store.fail = nil
	if n, err := k.Rewrap(ctx, "t1"); n != 2 || err != nil {
		t.Fatalf("resumed Rewrap = %d, %v; want the 2 that failed", n, err)
	}
	assertAllDecrypt(t, f.keyring(), cts)
}

func TestRewrapStopsWhenEverythingFails(t *testing.T) {
	f := newFixture(t, "t1")
	seed(t, f.keyring(), "t1", 5)
	store := &flakyStore{MemoryKeyStore: f.store, fail: map[string]bool{}}
	for i := range 5 {
		store.fail[fmt.Sprintf("s%02d", i)] = true
	}
	k := f.keyring(func(c *Config) { c.Keys, c.BatchSize, c.KEKGeneration = store, 2, "2" })
	done := make(chan struct{})
	go func() {
		defer close(done)
		if n, err := k.Rewrap(context.Background(), "t1"); n != 0 || err == nil {
			t.Errorf("Rewrap = %d, %v; want 0 and errors", n, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Rewrap did not stop when every key failed")
	}
}

// shredOnGet simulates another process shredding each key just after a job
// reads it.
type shredOnGet struct{ *MemoryKeyStore }

func (s shredOnGet) Get(ctx context.Context, tenantID, subjectID string) (WrappedKey, error) {
	wk, err := s.MemoryKeyStore.Get(ctx, tenantID, subjectID)
	if err == nil {
		err = s.Delete(ctx, tenantID, subjectID)
	}
	return wk, err
}

func TestJobsDoNotResurrectShreddedKeys(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	seed(t, f.keyring(), "t1", 3)
	k := f.keyring(func(c *Config) { c.Keys, c.KEKGeneration = shredOnGet{f.store}, "2" })
	if n, err := k.Rewrap(ctx, "t1"); n != 0 || err != nil {
		t.Errorf("Rewrap = %d, %v; want 0", n, err)
	}
	if f.store.Len() != 0 {
		t.Errorf("Rewrap brought %d shredded keys back", f.store.Len())
	}
}

// keyID is the tink key id a TINK-prefixed ciphertext names.
func keyID(ct []byte) uint32 { return binary.BigEndian.Uint32(ct[1:5]) }

func TestRotate(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	k := f.keyring(func(c *Config) { c.BatchSize = 2 })
	cts := seed(t, k, "t1", 5)
	aad := emailAAD("t1", "s00")
	firstKey := keyID(cts["s00"])

	const period = 90 * 24 * time.Hour
	if n, err := k.Rotate(ctx, "t1", period); n != 0 || err != nil {
		t.Fatalf("Rotate of fresh keys = %d, %v; want 0", n, err)
	}

	f.clock.Advance(period + time.Hour)
	if n, err := k.Rotate(ctx, "t1", period); n != 5 || err != nil {
		t.Fatalf("Rotate = %d, %v; want 5", n, err)
	}
	wk := f.wrapped("t1", "s00")
	if !wk.RotatedAt.Equal(f.clock.Now()) || !wk.RewrappedAt.IsZero() {
		t.Errorf("RotatedAt = %v, RewrappedAt = %v", wk.RotatedAt, wk.RewrappedAt)
	}
	h, err := k.unwrap(ctx, wk)
	if err != nil {
		t.Fatal(err)
	}
	primary := h.KeysetInfo().GetPrimaryKeyId()
	if h.Len() != 2 || primary == firstKey {
		t.Fatalf("keyset has %d keys with primary %d; want 2 with a new primary", h.Len(), primary)
	}

	// Old ciphertexts still decrypt; new ones use the new primary.
	assertAllDecrypt(t, k, cts)
	assertAllDecrypt(t, f.keyring(), cts)
	ct := mustEncrypt(t, k, aad, "after")
	if keyID(ct) != primary {
		t.Errorf("new ciphertext uses key %d, want the new primary %d", keyID(ct), primary)
	}
	assertDecrypts(t, f.keyring(), aad, ct, "after")

	if n, err := k.Rotate(ctx, "t1", period); n != 0 || err != nil {
		t.Errorf("second Rotate = %d, %v; want 0", n, err)
	}
	f.clock.Advance(period + time.Hour)
	if n, err := k.Rotate(ctx, "t1", period); n != 5 || err != nil {
		t.Fatalf("third Rotate = %d, %v; want 5", n, err)
	}
	if h, err := k.unwrap(ctx, f.wrapped("t1", "s00")); err != nil || h.Len() != 3 {
		t.Fatalf("keyset after two rotations: %v keys, %v; want 3", h.Len(), err)
	}
	assertAllDecrypt(t, f.keyring(), cts)
	assertDecrypts(t, f.keyring(), aad, ct, "after")
}

func TestRotateAlsoRewraps(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	cts := seed(t, f.keyring(), "t1", 2)
	f.tenants["t1"] = f.newKEK()
	f.clock.Advance(time.Hour)
	if n, err := f.keyring().Rotate(ctx, "t1", 0); n != 2 || err != nil {
		t.Fatalf("Rotate = %d, %v; want 2", n, err)
	}
	wk := f.wrapped("t1", "s00")
	if wk.KEKURI != f.tenants["t1"] || !wk.RewrappedAt.Equal(f.clock.Now()) {
		t.Errorf("rotated key not re-wrapped under the new KEK: %+v", wk)
	}
	assertAllDecrypt(t, f.keyring(), cts)
}

func TestStaleReplicaReloadsAfterRotation(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	writer, reader := f.keyring(), f.keyring()
	aad := emailAAD("t1", "alice")
	old := mustEncrypt(t, writer, aad, "old")
	assertDecrypts(t, reader, aad, old, "old") // reader caches the one-key keyset

	f.clock.Advance(time.Hour)
	if n, err := f.keyring().Rotate(ctx, "t1", time.Minute); n != 1 || err != nil {
		t.Fatalf("Rotate = %d, %v", n, err)
	}
	writer.Evict("t1", "alice")
	fresh := mustEncrypt(t, writer, aad, "fresh")
	// reader's cached keyset lacks the new primary: it must reload, not fail.
	assertDecrypts(t, reader, aad, fresh, "fresh")
	assertDecrypts(t, reader, aad, old, "old")
}

func TestRotateNeedsRotationLister(t *testing.T) {
	f := newFixture(t, "t1")
	k := f.keyring(func(c *Config) { c.Keys = putOnlyStore{f.store} })
	if _, err := k.Rotate(context.Background(), "t1", time.Hour); !errors.Is(err, ErrRotateUnsupported) {
		t.Errorf("Rotate = %v, want ErrRotateUnsupported", err)
	}
	if _, err := f.keyring().Rotate(context.Background(), "t1", -time.Hour); err == nil {
		t.Error("Rotate accepted a negative age")
	}
}
