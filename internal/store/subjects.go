// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SubjectKind is what a subject stands for.
type SubjectKind string

const (
	// SubjectPerson is a person: a profile with skills, interests, availability and email.
	SubjectPerson SubjectKind = "person"
	// SubjectTenant is the tenant itself, the subject of tenant secrets. A tenant has at most one.
	SubjectTenant SubjectKind = "tenant"
)

// Subject is someone git records refer to by opaque id.
type Subject struct {
	// ID is the opaque subject id, from [NewSubjectID].
	ID string
	// TenantID is the owning tenant.
	TenantID uuid.UUID
	// Kind is what the subject stands for.
	Kind SubjectKind
	// ProfileCiphertext is the encrypted profile, opaque here. It is nil before the first profile and after a shred.
	ProfileCiphertext []byte
	// CreatedAt is when the subject was created.
	CreatedAt time.Time
	// UpdatedAt is when the profile last changed.
	UpdatedAt time.Time
	// ShreddedAt is when the subject was crypto-shredded, or nil.
	ShreddedAt *time.Time
}

// Subjects is the repository over subjects. Every method runs in [DB.WithTenant].
type Subjects struct {
	db *DB
}

// Subjects returns the subject repository.
func (db *DB) Subjects() Subjects {
	return Subjects{db: db}
}

const subjectColumns = `id, tenant_id, kind, profile_ciphertext, created_at, updated_at, shredded_at`

func scanSubject(row pgx.Row) (Subject, error) {
	var s Subject
	err := row.Scan(&s.ID, &s.TenantID, &s.Kind, &s.ProfileCiphertext, &s.CreatedAt, &s.UpdatedAt, &s.ShreddedAt)
	return s, err
}

// Create inserts s and returns it as stored. s.TenantID and s.Kind are required; an empty s.ID gets a new id. The id
// is the caller's to choose because the profile's associated data binds it, so the caller usually needs it before
// encrypting. The subject must exist before its key is put in [SubjectKeys].
func (r Subjects) Create(ctx context.Context, s Subject) (Subject, error) {
	if s.ID == "" {
		s.ID = NewSubjectID()
	}
	var out Subject
	err := r.db.WithTenant(ctx, s.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanSubject(tx.QueryRow(ctx,
			`INSERT INTO subjects (id, tenant_id, kind, profile_ciphertext) VALUES ($1, $2, $3, $4)
			 RETURNING `+subjectColumns,
			s.ID, s.TenantID, s.Kind, s.ProfileCiphertext))
		return err
	})
	if isUniqueViolation(err) {
		return Subject{}, fmt.Errorf("store: subject %s: %w", s.ID, ErrAlreadyExists)
	}
	if err != nil {
		return Subject{}, fmt.Errorf("store: creating subject %s: %w", s.ID, err)
	}
	return out, nil
}

// Get returns the tenant's subject id, or [ErrNotFound].
func (r Subjects) Get(ctx context.Context, tenantID uuid.UUID, id string) (Subject, error) {
	var out Subject
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanSubject(tx.QueryRow(ctx, `SELECT `+subjectColumns+` FROM subjects WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return Subject{}, notFound(err, "subject "+id)
	}
	return out, nil
}

// Shredded reports whether the tenant's subject id has been crypto-shredded. A missing subject is [ErrNotFound].
func (r Subjects) Shredded(ctx context.Context, tenantID uuid.UUID, id string) (bool, error) {
	var shredded bool
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT shredded_at IS NOT NULL FROM subjects WHERE id = $1`, id).Scan(&shredded)
	})
	if err != nil {
		return false, notFound(err, "subject "+id)
	}
	return shredded, nil
}

// UpdateProfile replaces the subject's profile ciphertext. A shredded subject is [ErrShredded]; a missing one is
// [ErrNotFound].
func (r Subjects) UpdateProfile(ctx context.Context, tenantID uuid.UUID, id string, ciphertext []byte) error {
	return r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var shredded bool
		err := tx.QueryRow(ctx, `SELECT shredded_at IS NOT NULL FROM subjects WHERE id = $1 FOR UPDATE`, id).
			Scan(&shredded)
		if err != nil {
			return notFound(err, "subject "+id)
		}
		if shredded {
			return fmt.Errorf("store: subject %s: %w", id, ErrShredded)
		}
		_, err = tx.Exec(ctx,
			`UPDATE subjects SET profile_ciphertext = $2, updated_at = now() WHERE id = $1`, id, ciphertext)
		if err != nil {
			return fmt.Errorf("store: updating subject %s: %w", id, err)
		}
		return nil
	})
}

// MarkShredded crypto-shreds the subject in one transaction: it sets shredded_at, clears the profile ciphertext and
// deletes the subject's wrapped DEK from subject_keys. Shredding twice is not an error; a missing subject is
// [ErrNotFound]. The subject row stays so the id in git records still resolves, to "shredded".
//
// The subject row is updated before the key is deleted, so a concurrent [SubjectKeys.Put] (which holds the subject
// row FOR SHARE) either commits first and has its key deleted here, or waits and then sees the shred.
func (r Subjects) MarkShredded(ctx context.Context, tenantID uuid.UUID, id string) error {
	return r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE subjects SET profile_ciphertext = NULL, shredded_at = coalesce(shredded_at, now()),
			        updated_at = now()
			 WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("store: shredding subject %s: %w", id, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("store: subject %s: %w", id, ErrNotFound)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM subject_keys WHERE subject_id = $1`, id); err != nil {
			return fmt.Errorf("store: deleting key of subject %s: %w", id, err)
		}
		return nil
	})
}
