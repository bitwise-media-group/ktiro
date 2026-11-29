// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// OutboxState is where an outbox entry is in its life.
type OutboxState string

const (
	// OutboxPending is waiting to be claimed, from its NotBefore on.
	OutboxPending OutboxState = "pending"
	// OutboxSending is claimed by a worker that is pushing it.
	OutboxSending OutboxState = "sending"
	// OutboxSent is in git, at CommitSHA.
	OutboxSent OutboxState = "sent"
	// OutboxFailed has given up; LastError says why.
	OutboxFailed OutboxState = "failed"
)

// OutboxEntry is one commit waiting to go to git.
type OutboxEntry struct {
	// ID orders entries; claims take the lowest claimable id first.
	ID int64
	// TenantID is the owning tenant.
	TenantID uuid.UUID
	// Repo is the repository to commit to, as owner/name.
	Repo string
	// Branch is the branch to commit to.
	Branch string
	// Message is the commit message.
	Message string
	// Files is the commit's content as JSON, opaque here; its shape belongs to the git writer.
	Files json.RawMessage
	// State is where the entry is.
	State OutboxState
	// Attempts counts claims. It also fences MarkSent and MarkFailed to the claim that returned the entry.
	Attempts int
	// LastError is the cause of the last failure, or empty.
	LastError string
	// CommitSHA is the commit the entry became, once sent.
	CommitSHA string
	// CreatedAt is when the entry was enqueued.
	CreatedAt time.Time
	// NotBefore is the earliest time the entry may be claimed.
	NotBefore time.Time
	// ClaimedAt is when the current or last claim was taken, or nil.
	ClaimedAt *time.Time
	// SentAt is when the entry was marked sent, or nil.
	SentAt *time.Time
}

// Outbox is the repository over the git outbox. Every method runs in [DB.WithTenant].
type Outbox struct {
	db *DB
}

// Outbox returns the git outbox repository.
func (db *DB) Outbox() Outbox {
	return Outbox{db: db}
}

const outboxColumns = `id, tenant_id, repo, branch, message, files, state, attempts, coalesce(last_error, ''),
	coalesce(commit_sha, ''), created_at, not_before, claimed_at, sent_at`

func scanOutboxEntry(row pgx.Row) (OutboxEntry, error) {
	var e OutboxEntry
	err := row.Scan(&e.ID, &e.TenantID, &e.Repo, &e.Branch, &e.Message, &e.Files, &e.State, &e.Attempts,
		&e.LastError, &e.CommitSHA, &e.CreatedAt, &e.NotBefore, &e.ClaimedAt, &e.SentAt)
	return e, err
}

// Enqueue adds a pending entry for e.TenantID with e's Repo, Branch, Message and Files, and returns it as stored.
func (r Outbox) Enqueue(ctx context.Context, e OutboxEntry) (OutboxEntry, error) {
	if len(e.Files) == 0 {
		return OutboxEntry{}, errors.New("store: outbox entry has no files")
	}
	var out OutboxEntry
	err := r.db.WithTenant(ctx, e.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = scanOutboxEntry(tx.QueryRow(ctx,
			`INSERT INTO outbox (tenant_id, repo, branch, message, files) VALUES ($1, $2, $3, $4, $5)
			 RETURNING `+outboxColumns,
			e.TenantID, e.Repo, e.Branch, e.Message, e.Files))
		return err
	})
	if err != nil {
		return OutboxEntry{}, fmt.Errorf("store: enqueueing outbox entry: %w", err)
	}
	return out, nil
}

// Claim takes the tenant's oldest claimable entry, moves it to sending and returns it; [ErrNotFound] means there is
// none. An entry is claimable when it is pending and due, or when it has been sending for longer than staleAfter (its
// worker is presumed dead); a staleAfter of zero never reclaims. Concurrent claimers skip each other's locked rows
// (FOR UPDATE SKIP LOCKED), so each entry goes to exactly one of them.
func (r Outbox) Claim(ctx context.Context, tenantID uuid.UUID, staleAfter time.Duration) (OutboxEntry, error) {
	var out OutboxEntry
	err := r.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = claimOutbox(ctx, tx, staleAfter)
		return err
	})
	if err != nil {
		return OutboxEntry{}, notFound(err, "claimable outbox entry")
	}
	return out, nil
}

// claimOutbox is Claim inside a tenant transaction.
func claimOutbox(ctx context.Context, tx pgx.Tx, staleAfter time.Duration) (OutboxEntry, error) {
	return scanOutboxEntry(tx.QueryRow(ctx,
		`UPDATE outbox SET state = 'sending', attempts = attempts + 1, claimed_at = now()
		 WHERE id = (
		     SELECT id FROM outbox
		     WHERE (state = 'pending' AND not_before <= now())
		        OR ($1::bigint > 0 AND state = 'sending' AND claimed_at <= now() - $1::bigint * interval '1 microsecond')
		     ORDER BY id
		     LIMIT 1
		     FOR UPDATE SKIP LOCKED)
		 RETURNING `+outboxColumns,
		staleAfter.Microseconds()))
}

// MarkSent records that e, as returned by Claim, is in git at commitSHA. It is [ErrConflict] if the claim is no longer
// e's: the entry was reclaimed or already settled.
func (r Outbox) MarkSent(ctx context.Context, e OutboxEntry, commitSHA string) error {
	if commitSHA == "" {
		return errors.New("store: marking outbox entry sent needs a commit sha")
	}
	return r.settle(ctx, e,
		`UPDATE outbox SET state = 'sent', commit_sha = $3, sent_at = now()
		 WHERE id = $1 AND state = 'sending' AND attempts = $2`, commitSHA)
}

// MarkFailed records that pushing e, as returned by Claim, failed with cause. With retryAfter above zero the entry
// goes back to pending and is claimable again after retryAfter; with zero it is failed for good. It is [ErrConflict]
// if the claim is no longer e's.
func (r Outbox) MarkFailed(ctx context.Context, e OutboxEntry, cause string, retryAfter time.Duration) error {
	if retryAfter > 0 {
		return r.settle(ctx, e,
			`UPDATE outbox SET state = 'pending', last_error = $3,
			        not_before = now() + $4::bigint * interval '1 microsecond'
			 WHERE id = $1 AND state = 'sending' AND attempts = $2`, cause, retryAfter.Microseconds())
	}
	return r.settle(ctx, e,
		`UPDATE outbox SET state = 'failed', last_error = $3
		 WHERE id = $1 AND state = 'sending' AND attempts = $2`, cause)
}

func (r Outbox) settle(ctx context.Context, e OutboxEntry, query string, args ...any) error {
	return r.db.WithTenant(ctx, e.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, query, append([]any{e.ID, e.Attempts}, args...)...)
		if err != nil {
			return fmt.Errorf("store: settling outbox entry %d: %w", e.ID, err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("store: outbox entry %d is not claimed at attempt %d: %w", e.ID, e.Attempts, ErrConflict)
		}
		return nil
	})
}
