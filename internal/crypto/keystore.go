// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	// ErrKeyNotFound reports that a subject has no wrapped DEK: it was never
	// written, or it was shredded.
	ErrKeyNotFound = errors.New("crypto: subject key not found")

	// ErrKeyExists is a KeyInserter's report that the subject already has a
	// wrapped DEK.
	ErrKeyExists = errors.New("crypto: subject key exists")
)

// WrappedKey is one subject's DEK keyset, encrypted by the tenant's KEK. It
// is one row of subject_keys.
type WrappedKey struct {
	// TenantID and SubjectID identify the subject.
	TenantID, SubjectID string
	// KEKURI is the KEK the keyset is wrapped under, as the tenant's
	// spec.kms.keyURI named it when the keyset was last written.
	KEKURI string
	// KEKVersion is the opaque KEK version token recorded at that write; the
	// rewrap job re-wraps every key whose token is not the current one.
	KEKVersion string
	// Keyset is the tink EncryptedKeyset (binary), wrapped with associated
	// data ktiro.dek.v1|tenant_id|subject_id.
	Keyset []byte
	// CreatedAt is when the DEK was made.
	CreatedAt time.Time
	// RewrappedAt is the last rewrap; zero when never.
	RewrappedAt time.Time
	// RotatedAt is the last primary rotation; zero when never.
	RotatedAt time.Time
}

// LastRotated is RotatedAt, or CreatedAt for a keyset never rotated: when its
// current primary was made.
func (k WrappedKey) LastRotated() time.Time {
	if k.RotatedAt.IsZero() {
		return k.CreatedAt
	}
	return k.RotatedAt
}

// KeyStore persists wrapped DEKs.
type KeyStore interface {
	// Get returns the subject's wrapped key; ErrKeyNotFound when absent.
	Get(ctx context.Context, tenantID, subjectID string) (WrappedKey, error)
	// Put inserts or replaces the subject's wrapped key.
	Put(ctx context.Context, key WrappedKey) error
	// Delete removes the subject's wrapped key. Deleting an absent key is not
	// an error.
	Delete(ctx context.Context, tenantID, subjectID string) error
	// ListForRewrap returns up to limit of the tenant's keys whose KEKVersion
	// is not notKEKVersion, in a stable order.
	ListForRewrap(ctx context.Context, tenantID, notKEKVersion string, limit int) ([]WrappedKey, error)
}

// KeyInserter is implemented by a KeyStore that can insert a key only if the
// subject has none (INSERT … ON CONFLICT DO NOTHING). The keyring uses it to
// create a DEK on first use, so two processes racing to create one cannot
// overwrite each other's; without it, creation is safe only within one
// process.
type KeyInserter interface {
	// Insert stores key unless the subject already has one, in which case it
	// fails with ErrKeyExists and changes nothing.
	Insert(ctx context.Context, key WrappedKey) error
}

// KeyUpdater is implemented by a KeyStore that can replace a key only if
// the subject still has one (UPDATE … WHERE, no insert). The rewrap and
// rotate jobs write through it, so a key another process shreds while a job
// holds it is not brought back; without it they write with Put.
type KeyUpdater interface {
	// Update replaces the subject's key; it fails with ErrKeyNotFound, and
	// stores nothing, when the subject has none.
	Update(ctx context.Context, key WrappedKey) error
}

// RotationLister is implemented by a KeyStore that supports the rotate job.
type RotationLister interface {
	// ListForRotate returns up to limit of the tenant's keys whose
	// LastRotated (coalesce(rotated_at, created_at)) is before
	// rotatedBefore, in a stable order.
	ListForRotate(ctx context.Context, tenantID string, rotatedBefore time.Time, limit int) ([]WrappedKey, error)
}

// TenantKEKs resolves a tenant's current KEK URI: the Tenant's
// spec.kms.keyURI.
type TenantKEKs interface {
	// KEKURI returns the tenant's KEK URI.
	KEKURI(ctx context.Context, tenantID string) (string, error)
}

// TenantKEKMap is a fixed TenantKEKs, by tenant id.
type TenantKEKMap map[string]string

// KEKURI implements TenantKEKs.
func (m TenantKEKMap) KEKURI(_ context.Context, tenantID string) (string, error) {
	uri, ok := m[tenantID]
	if !ok || uri == "" {
		return "", fmt.Errorf("crypto: tenant %q has no KEK", tenantID)
	}
	return uri, nil
}

// ShredChecker reports whether a subject has been shredded. The keyring asks
// before creating a DEK, so a write for a shredded subject fails with
// ErrShredded instead of silently minting a new key, and after a failed read,
// so the read reports ErrShredded rather than plain ErrKeyNotFound.
type ShredChecker interface {
	// Shredded reports whether the subject has been shredded.
	Shredded(ctx context.Context, tenantID, subjectID string) (bool, error)
}

// MemoryKeyStore is an in-memory KeyStore that is also a KeyInserter,
// KeyUpdater and RotationLister, for tests and local development.
type MemoryKeyStore struct {
	mu   sync.Mutex
	keys map[[2]string]WrappedKey
}

var (
	_ KeyStore       = (*MemoryKeyStore)(nil)
	_ KeyInserter    = (*MemoryKeyStore)(nil)
	_ KeyUpdater     = (*MemoryKeyStore)(nil)
	_ RotationLister = (*MemoryKeyStore)(nil)
)

// NewMemoryKeyStore returns an empty MemoryKeyStore.
func NewMemoryKeyStore() *MemoryKeyStore {
	return &MemoryKeyStore{keys: map[[2]string]WrappedKey{}}
}

// Get implements KeyStore.
func (s *MemoryKeyStore) Get(_ context.Context, tenantID, subjectID string) (WrappedKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.keys[[2]string{tenantID, subjectID}]
	if !ok {
		return WrappedKey{}, ErrKeyNotFound
	}
	return cloneKey(k), nil
}

// Put implements KeyStore.
func (s *MemoryKeyStore) Put(_ context.Context, key WrappedKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[[2]string{key.TenantID, key.SubjectID}] = cloneKey(key)
	return nil
}

// Insert implements KeyInserter.
func (s *MemoryKeyStore) Insert(_ context.Context, key WrappedKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := [2]string{key.TenantID, key.SubjectID}
	if _, ok := s.keys[id]; ok {
		return ErrKeyExists
	}
	s.keys[id] = cloneKey(key)
	return nil
}

// Update implements KeyUpdater.
func (s *MemoryKeyStore) Update(_ context.Context, key WrappedKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := [2]string{key.TenantID, key.SubjectID}
	if _, ok := s.keys[id]; !ok {
		return ErrKeyNotFound
	}
	s.keys[id] = cloneKey(key)
	return nil
}

// Delete implements KeyStore.
func (s *MemoryKeyStore) Delete(_ context.Context, tenantID, subjectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.keys, [2]string{tenantID, subjectID})
	return nil
}

// ListForRewrap implements KeyStore.
func (s *MemoryKeyStore) ListForRewrap(
	_ context.Context, tenantID, notKEKVersion string, limit int,
) ([]WrappedKey, error) {
	return s.list(tenantID, limit, func(k WrappedKey) bool { return k.KEKVersion != notKEKVersion }), nil
}

// ListForRotate implements RotationLister.
func (s *MemoryKeyStore) ListForRotate(
	_ context.Context, tenantID string, rotatedBefore time.Time, limit int,
) ([]WrappedKey, error) {
	return s.list(tenantID, limit, func(k WrappedKey) bool { return k.LastRotated().Before(rotatedBefore) }), nil
}

// Len is the number of keys held, across tenants.
func (s *MemoryKeyStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.keys)
}

func (s *MemoryKeyStore) list(tenantID string, limit int, match func(WrappedKey) bool) []WrappedKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []WrappedKey
	for id, k := range s.keys {
		if id[0] == tenantID && match(k) {
			out = append(out, cloneKey(k))
		}
	}
	slices.SortFunc(out, func(a, b WrappedKey) int { return strings.Compare(a.SubjectID, b.SubjectID) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func cloneKey(k WrappedKey) WrappedKey {
	k.Keyset = slices.Clone(k.Keyset)
	return k
}
