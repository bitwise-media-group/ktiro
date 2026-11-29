// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/bitwise-media-group/ktiro/internal/crypto"
)

// CryptoKeys adapts the subject_keys and subjects tables to internal/crypto's key-store interfaces, so a
// crypto.Keyring persists wrapped DEKs here: pass it as both Config.Keys and Config.Shredded. Every call runs in its
// own WithTenant transaction, so row-level security scopes it to the tenant it names.
//
// Writes go through without a generation (unconditional upsert or update); the keyring serialises writes per
// subject itself. The store sets rewrapped_at and rotated_at in SQL, so the timestamps crypto passes in are ignored.
type CryptoKeys struct {
	keys     SubjectKeys
	subjects Subjects
}

// CryptoKeys returns the adapter over db.
func (db *DB) CryptoKeys() CryptoKeys {
	return CryptoKeys{keys: db.SubjectKeys(), subjects: db.Subjects()}
}

var (
	_ crypto.KeyStore       = CryptoKeys{}
	_ crypto.KeyInserter    = CryptoKeys{}
	_ crypto.KeyUpdater     = CryptoKeys{}
	_ crypto.RotationLister = CryptoKeys{}
	_ crypto.ShredChecker   = CryptoKeys{}
)

// Get implements crypto.KeyStore.
func (c CryptoKeys) Get(ctx context.Context, tenantID, subjectID string) (crypto.WrappedKey, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return crypto.WrappedKey{}, err
	}
	k, err := c.keys.Get(ctx, tid, subjectID)
	if err != nil {
		return crypto.WrappedKey{}, mapKeyErr(err)
	}
	return toWrapped(k), nil
}

// Put implements crypto.KeyStore: an unconditional upsert.
func (c CryptoKeys) Put(ctx context.Context, key crypto.WrappedKey) error {
	_, err := c.keys.Put(ctx, fromWrapped(key))
	return mapKeyErr(err)
}

// Insert implements crypto.KeyInserter: it stores key only when the subject has none.
func (c CryptoKeys) Insert(ctx context.Context, key crypto.WrappedKey) error {
	_, err := c.keys.Insert(ctx, fromWrapped(key))
	return mapKeyErr(err)
}

// Update implements crypto.KeyUpdater: it never inserts, so a job cannot bring back a shredded key.
func (c CryptoKeys) Update(ctx context.Context, key crypto.WrappedKey) error {
	_, err := c.keys.Update(ctx, fromWrapped(key))
	return mapKeyErr(err)
}

// Delete implements crypto.KeyStore; deleting an absent key is not an error.
func (c CryptoKeys) Delete(ctx context.Context, tenantID, subjectID string) error {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return err
	}
	return c.keys.Delete(ctx, tid, subjectID)
}

// ListForRewrap implements crypto.KeyStore.
func (c CryptoKeys) ListForRewrap(
	ctx context.Context, tenantID, notKEKVersion string, limit int,
) ([]crypto.WrappedKey, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return nil, err
	}
	ks, err := c.keys.ListForRewrap(ctx, tid, notKEKVersion, limit)
	return toWrappedAll(ks), err
}

// ListForRotate implements crypto.RotationLister.
func (c CryptoKeys) ListForRotate(
	ctx context.Context, tenantID string, rotatedBefore time.Time, limit int,
) ([]crypto.WrappedKey, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return nil, err
	}
	ks, err := c.keys.ListForRotate(ctx, tid, rotatedBefore, limit)
	return toWrappedAll(ks), err
}

// Shredded implements crypto.ShredChecker from the subjects table's shredded flag. An unknown subject is reported
// as not found, so the keyring refuses to mint a key for a subject row that does not exist.
func (c CryptoKeys) Shredded(ctx context.Context, tenantID, subjectID string) (bool, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return false, err
	}
	return c.subjects.Shredded(ctx, tid, subjectID)
}

func parseTenant(id string) (uuid.UUID, error) {
	tid, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: tenant id %q: %w", id, err)
	}
	return tid, nil
}

// mapKeyErr translates the store's sentinels into the ones crypto matches, keeping the store's in the chain.
func mapKeyErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrShredded):
		return errors.Join(crypto.ErrKeyNotFound, err)
	case errors.Is(err, ErrAlreadyExists):
		return errors.Join(crypto.ErrKeyExists, err)
	default:
		return err
	}
}

func toWrapped(k SubjectKey) crypto.WrappedKey {
	w := crypto.WrappedKey{
		TenantID: k.TenantID, SubjectID: k.SubjectID, KEKURI: k.KEKURI, KEKVersion: k.KEKVersion,
		Keyset: k.Keyset, CreatedAt: k.CreatedAt,
	}
	if k.RewrappedAt != nil {
		w.RewrappedAt = *k.RewrappedAt
	}
	if k.RotatedAt != nil {
		w.RotatedAt = *k.RotatedAt
	}
	return w
}

func toWrappedAll(ks []SubjectKey) []crypto.WrappedKey {
	out := make([]crypto.WrappedKey, 0, len(ks))
	for _, k := range ks {
		out = append(out, toWrapped(k))
	}
	return out
}

func fromWrapped(w crypto.WrappedKey) SubjectKey {
	return SubjectKey{
		TenantID: w.TenantID, SubjectID: w.SubjectID, KEKURI: w.KEKURI, KEKVersion: w.KEKVersion, Keyset: w.Keyset,
	}
}
