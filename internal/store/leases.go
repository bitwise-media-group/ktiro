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

var (
	// ErrLeaseHeld is returned by [Leases.Acquire] when another holder has an unexpired lease.
	ErrLeaseHeld = errors.New("store: lease held by another holder")
	// ErrLeaseLost is returned by [Leases.Renew] and [Leases.Release] when the caller no longer holds the lease: it
	// expired and was taken, or never existed.
	ErrLeaseLost = errors.New("store: lease not held")
)

// Lease is a WIP lease: holder is working on phase of an intent until ExpiresAt.
type Lease struct {
	// TenantID is the owning tenant.
	TenantID uuid.UUID
	// IntentID is the intent the lease covers; one lease per intent.
	IntentID string
	// Phase is the lifecycle phase being worked.
	Phase string
	// Holder identifies who holds the lease: a person's subject id or an agent session.
	Holder string
	// ExpiresAt is when the lease lapses unless renewed, by the database clock.
	ExpiresAt time.Time
}

// Leases is the repository over WIP leases. Every method runs in [DB.WithTenant], and expiry is judged by the
// database clock, so replicas with skewed clocks agree.
type Leases struct {
	db *DB
}

// Leases returns the WIP lease repository.
func (db *DB) Leases() Leases {
	return Leases{db: db}
}

const leaseColumns = `tenant_id, intent_id, phase, holder, expires_at`

func scanLease(row pgx.Row) (Lease, error) {
	var l Lease
	err := row.Scan(&l.TenantID, &l.IntentID, &l.Phase, &l.Holder, &l.ExpiresAt)
	return l, err
}

// Acquire takes the lease on the tenant's intent for holder, for ttl, if it is free, expired, or already holder's (in
// which case the phase and expiry are replaced). Otherwise it returns [ErrLeaseHeld].
func (r Leases) Acquire(
	ctx context.Context, tenantID uuid.UUID, intentID, phase, holder string, ttl time.Duration,
) (Lease, error) {
	if ttl <= 0 {
		return Lease{}, errors.New("store: lease ttl must be positive")
	}
	var out Lease
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanLease(tx.QueryRow(ctx,
			`INSERT INTO leases (tenant_id, intent_id, phase, holder, expires_at)
			 VALUES ($1, $2, $3, $4, now() + $5::bigint * interval '1 microsecond')
			 ON CONFLICT (tenant_id, intent_id) DO UPDATE
			     SET phase = EXCLUDED.phase, holder = EXCLUDED.holder, expires_at = EXCLUDED.expires_at
			     WHERE leases.expires_at <= now() OR leases.holder = EXCLUDED.holder
			 RETURNING `+leaseColumns,
			tenantID, intentID, phase, holder, ttl.Microseconds()))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Lease{}, fmt.Errorf("store: lease on intent %s: %w", intentID, ErrLeaseHeld)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("store: acquiring lease on intent %s: %w", intentID, err)
	}
	return out, nil
}

// Renew extends holder's unexpired lease on the tenant's intent to ttl from now. A lease that has expired or belongs
// to someone else is [ErrLeaseLost]; the holder must Acquire again.
func (r Leases) Renew(
	ctx context.Context, tenantID uuid.UUID, intentID, holder string, ttl time.Duration,
) (Lease, error) {
	if ttl <= 0 {
		return Lease{}, errors.New("store: lease ttl must be positive")
	}
	var out Lease
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanLease(tx.QueryRow(ctx,
			`UPDATE leases SET expires_at = now() + $3::bigint * interval '1 microsecond'
			 WHERE intent_id = $1 AND holder = $2 AND expires_at > now()
			 RETURNING `+leaseColumns,
			intentID, holder, ttl.Microseconds()))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Lease{}, fmt.Errorf("store: lease on intent %s: %w", intentID, ErrLeaseLost)
	}
	if err != nil {
		return Lease{}, fmt.Errorf("store: renewing lease on intent %s: %w", intentID, err)
	}
	return out, nil
}

// Release gives up holder's lease on the tenant's intent, expired or not. If someone else holds it, or nobody does,
// it is [ErrLeaseLost] and nothing changes.
func (r Leases) Release(ctx context.Context, tenantID uuid.UUID, intentID, holder string) error {
	return r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM leases WHERE intent_id = $1 AND holder = $2`, intentID, holder)
		if err != nil {
			return fmt.Errorf("store: releasing lease on intent %s: %w", intentID, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("store: lease on intent %s: %w", intentID, ErrLeaseLost)
		}
		return nil
	})
}
