// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SubjectKey is a subject's DEK as stored: a Tink keyset wrapped by the tenant's KEK. It is a plain store-local struct
// so internal/crypto's key store can be adapted to it without either package importing the other.
type SubjectKey struct {
	// TenantID is the owning tenant's id in canonical uuid form.
	TenantID string
	// SubjectID is the subject the key belongs to.
	SubjectID string
	// KEKURI names the tenant KEK that wrapped Keyset (a gcp-kms://, aws-kms:// or fake-kms:// URI).
	KEKURI string
	// KEKVersion is the KEK version that wrapped Keyset; the rewrap job looks for keys not at the current version.
	KEKVersion string
	// Keyset is the wrapped Tink keyset, opaque here.
	Keyset []byte
	// Generation counts writes to the key. Get and ListForRewrap return it; passing it back to Put makes the write
	// conditional on nobody having written since. Zero makes Put unconditional.
	Generation int64
	// CreatedAt is when the key was first stored.
	CreatedAt time.Time
	// RewrappedAt is when Put last changed the KEK URI or version, or nil.
	RewrappedAt *time.Time
	// RotatedAt is when Put last changed the keyset under the same KEK version, or nil.
	RotatedAt *time.Time
}

// SubjectKeys is the repository over subject_keys. Every method runs in [DB.WithTenant].
type SubjectKeys struct {
	db *DB
}

// SubjectKeys returns the subject key repository.
func (db *DB) SubjectKeys() SubjectKeys {
	return SubjectKeys{db: db}
}

const subjectKeyColumns = `tenant_id::text, subject_id, kek_uri, kek_version, keyset, generation, created_at,
	rewrapped_at, rotated_at`

// subjectKeyChanges is the SET list of every Put. A changed KEK is a rewrap; a changed keyset under the same KEK is a
// rotation.
const subjectKeyChanges = `
	kek_uri = $3::text, kek_version = $4::text, keyset = $5::bytea, generation = subject_keys.generation + 1,
	rewrapped_at = CASE WHEN (subject_keys.kek_uri, subject_keys.kek_version) IS DISTINCT FROM ($3::text, $4::text)
		THEN now() ELSE subject_keys.rewrapped_at END,
	rotated_at = CASE
		WHEN (subject_keys.kek_uri, subject_keys.kek_version) = ($3::text, $4::text) AND subject_keys.keyset <> $5::bytea
		THEN now() ELSE subject_keys.rotated_at END`

func scanSubjectKey(row pgx.Row) (SubjectKey, error) {
	var k SubjectKey
	err := row.Scan(&k.TenantID, &k.SubjectID, &k.KEKURI, &k.KEKVersion, &k.Keyset, &k.Generation, &k.CreatedAt,
		&k.RewrappedAt, &k.RotatedAt)
	return k, err
}

// Get returns the key of the tenant's subject, or [ErrNotFound] (which includes a shredded subject).
func (r SubjectKeys) Get(ctx context.Context, tenantID uuid.UUID, subjectID string) (SubjectKey, error) {
	var out SubjectKey
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanSubjectKey(tx.QueryRow(ctx,
			`SELECT `+subjectKeyColumns+` FROM subject_keys WHERE subject_id = $1`, subjectID))
		return err
	})
	if err != nil {
		return SubjectKey{}, notFound(err, "key of subject "+subjectID)
	}
	return out, nil
}

// Put stores key and returns it as stored, with its new generation.
//
// With key.Generation zero, Put inserts or overwrites. With a generation from Get or a list, Put is
// [SubjectKeys.Update]: it only updates an existing key still at that generation, and returns [ErrConflict]
// otherwise, so the rewrap and rotate jobs cannot silently undo each other or recreate a key deleted meanwhile. The
// subject must exist and not be shredded: a shredded subject is [ErrShredded], so no write can bring a shredded DEK
// back.
func (r SubjectKeys) Put(ctx context.Context, key SubjectKey) (SubjectKey, error) {
	if key.Generation > 0 {
		return r.Update(ctx, key)
	}
	return r.insert(ctx, key, `ON CONFLICT (subject_id) DO UPDATE SET `+subjectKeyChanges)
}

// Insert stores key only if the subject has no key yet, for creating a DEK on first use: of two processes racing, one
// wins and the other gets [ErrAlreadyExists] and should Get the winner's key. A shredded subject is [ErrShredded].
func (r SubjectKeys) Insert(ctx context.Context, key SubjectKey) (SubjectKey, error) {
	return r.insert(ctx, key, `ON CONFLICT (subject_id) DO NOTHING`)
}

func (r SubjectKeys) insert(ctx context.Context, key SubjectKey, onConflict string) (SubjectKey, error) {
	tenantID, err := uuid.Parse(key.TenantID)
	if err != nil {
		return SubjectKey{}, fmt.Errorf("store: subject key tenant id: %w", err)
	}
	var out SubjectKey
	err = r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		// FOR SHARE holds the subject row against a concurrent MarkShredded, which updates the subject before it
		// deletes the key, so the insert either lands before the shred (and is deleted by it) or sees it.
		var err error
		out, err = scanSubjectKey(tx.QueryRow(ctx,
			`INSERT INTO subject_keys (tenant_id, subject_id, kek_uri, kek_version, keyset)
			 SELECT $1::uuid, id, $3::text, $4::text, $5::bytea FROM subjects WHERE id = $2 AND shredded_at IS NULL FOR SHARE
			 `+onConflict+`
			 RETURNING `+subjectKeyColumns,
			tenantID, key.SubjectID, key.KEKURI, key.KEKVersion, key.Keyset))
		if errors.Is(err, pgx.ErrNoRows) {
			return r.whyNoInsert(ctx, tx, key.SubjectID)
		}
		return err
	})
	if err != nil {
		return SubjectKey{}, fmt.Errorf("store: putting key of subject %s: %w", key.SubjectID, err)
	}
	return out, nil
}

// Update replaces the key of an existing subject key and returns it as stored; it never inserts, so a key shredded
// while a job held it stays gone. With key.Generation zero it replaces whatever is there, and a missing key is
// [ErrNotFound]; with a generation it replaces only that generation, and anything else is [ErrConflict].
func (r SubjectKeys) Update(ctx context.Context, key SubjectKey) (SubjectKey, error) {
	tenantID, err := uuid.Parse(key.TenantID)
	if err != nil {
		return SubjectKey{}, fmt.Errorf("store: subject key tenant id: %w", err)
	}
	var out SubjectKey
	err = r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanSubjectKey(tx.QueryRow(ctx,
			`UPDATE subject_keys SET `+subjectKeyChanges+`
			 WHERE subject_id = $2::text AND tenant_id = $1::uuid AND ($6::bigint = 0 OR generation = $6::bigint)
			 RETURNING `+subjectKeyColumns,
			tenantID, key.SubjectID, key.KEKURI, key.KEKVersion, key.Keyset, key.Generation))
		switch {
		case errors.Is(err, pgx.ErrNoRows) && key.Generation > 0:
			return fmt.Errorf("not at generation %d: %w", key.Generation, ErrConflict)
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return SubjectKey{}, fmt.Errorf("store: updating key of subject %s: %w", key.SubjectID, err)
	}
	return out, nil
}

// whyNoInsert explains an insert that stored nothing: the key exists, or the subject is missing or shredded.
func (SubjectKeys) whyNoInsert(ctx context.Context, tx pgx.Tx, subjectID string) error {
	var exists, live, shredded bool
	err := tx.QueryRow(ctx,
		`SELECT EXISTS (SELECT FROM subject_keys WHERE subject_id = $1),
		        EXISTS (SELECT FROM subjects WHERE id = $1),
		        EXISTS (SELECT FROM subjects WHERE id = $1 AND shredded_at IS NOT NULL)`, subjectID,
	).Scan(&exists, &live, &shredded)
	switch {
	case err != nil:
		return err
	case shredded:
		return ErrShredded
	case exists:
		return ErrAlreadyExists
	case !live:
		return ErrNotFound
	}
	return ErrConflict
}

// Delete removes the key of the tenant's subject, which crypto-shreds everything encrypted for it. Deleting a key
// that is not there is not an error. [Subjects.MarkShredded] deletes the key and records the shred together.
func (r SubjectKeys) Delete(ctx context.Context, tenantID uuid.UUID, subjectID string) error {
	return r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM subject_keys WHERE subject_id = $1`, subjectID); err != nil {
			return fmt.Errorf("store: deleting key of subject %s: %w", subjectID, err)
		}
		return nil
	})
}

// ListForRewrap returns up to limit of the tenant's keys whose KEK version is not notKEKVersion, in subject id order,
// for the rewrap job. Rewrapping each and calling Put with its generation moves it out of the next page.
func (r SubjectKeys) ListForRewrap(
	ctx context.Context, tenantID uuid.UUID, notKEKVersion string, limit int,
) ([]SubjectKey, error) {
	return r.list(ctx, tenantID, `kek_version <> $1`, notKEKVersion, limit)
}

// ListForRotate returns up to limit of the tenant's keys whose primary was made before rotatedBefore (rotated_at, or
// created_at for a keyset never rotated), in subject id order, for the rotate job.
func (r SubjectKeys) ListForRotate(
	ctx context.Context, tenantID uuid.UUID, rotatedBefore time.Time, limit int,
) ([]SubjectKey, error) {
	return r.list(ctx, tenantID, `coalesce(rotated_at, created_at) < $1`, rotatedBefore, limit)
}

func (r SubjectKeys) list(
	ctx context.Context, tenantID uuid.UUID, where string, arg any, limit int,
) ([]SubjectKey, error) {
	if limit <= 0 {
		return nil, nil
	}
	var out []SubjectKey
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx,
			`SELECT `+subjectKeyColumns+` FROM subject_keys WHERE `+where+` ORDER BY subject_id LIMIT $2`, arg, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (SubjectKey, error) {
			return scanSubjectKey(row)
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("store: listing subject keys: %w", err)
	}
	return out, nil
}
