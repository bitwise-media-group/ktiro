// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ApplicationName is the application_name every ktiro connection reports to the server.
const ApplicationName = "ktiro"

var (
	// ErrNotFound is returned when the row asked for does not exist or is not visible to the tenant.
	ErrNotFound = errors.New("store: not found")
	// ErrAlreadyExists is returned when a create collides with an existing row.
	ErrAlreadyExists = errors.New("store: already exists")
	// ErrConflict is returned when a conditional write finds the row in another state than the caller expected: a
	// stale subject-key generation, or an outbox entry that is no longer claimed.
	ErrConflict = errors.New("store: conflict")
	// ErrShredded is returned when writing to a subject that has been crypto-shredded.
	ErrShredded = errors.New("store: subject is shredded")
	// ErrPrivilegedRole is returned by [Open] when the role is a superuser or has BYPASSRLS.
	ErrPrivilegedRole = errors.New("store: role bypasses row-level security")
)

// DB is the application's connection pool, logged in as the non-owner application role.
type DB struct {
	pool *pgxpool.Pool
}

// Open connects to cfg as the application role and returns a pool. It refuses a role that would bypass row-level
// security, so a misconfigured superuser login fails at start-up rather than leaking across tenants.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	pool, err := newPool(ctx, cfg)
	if err != nil {
		return nil, err
	}
	var privileged bool
	err = pool.QueryRow(ctx,
		`SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&privileged)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: checking role: %w", err)
	}
	if privileged {
		pool.Close()
		return nil, fmt.Errorf("%w: %s", ErrPrivilegedRole, cfg.Auth.User)
	}
	return &DB{pool: pool}, nil
}

// newPool builds and pings a pool for cfg with the connector for its auth mode.
func newPool(ctx context.Context, cfg Config) (*pgxpool.Pool, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	pc, err := pgxpool.ParseConfig(cfg.dsn())
	if err != nil {
		return nil, fmt.Errorf("store: parsing connection config: %w", err)
	}
	conn, err := NewConnector(cfg.Auth)
	if err != nil {
		return nil, err
	}
	if err := conn.Configure(ctx, pc); err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("store: creating pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: connecting to %s:%d/%s: %w", cfg.Host, cfg.port(), cfg.Name, err)
	}
	return pool, nil
}

// dsn renders c as a libpq keyword/value string without the credential, which the connector supplies.
func (c Config) dsn() string {
	kv := [][2]string{
		{"host", c.Host},
		{"port", strconv.Itoa(int(c.port()))},
		{"dbname", c.Name},
		{"user", c.Auth.User},
		{"sslmode", c.sslMode()},
		{"application_name", ApplicationName},
	}
	if c.RootCAFile != "" {
		kv = append(kv, [2]string{"sslrootcert", c.RootCAFile})
	}
	var b strings.Builder
	for i, p := range kv {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p[0])
		b.WriteString("='")
		b.WriteString(strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(p[1]))
		b.WriteByte('\'')
	}
	return b.String()
}

// Close closes every connection in the pool.
func (db *DB) Close() {
	db.pool.Close()
}

// Pool returns the underlying pool, for work outside a tenant such as health checks. Queries on tenant tables through
// it see no rows; use [DB.WithTenant] for those.
func (db *DB) Pool() *pgxpool.Pool {
	return db.pool
}

// WithTenant runs fn in a transaction scoped to tenantID: it first sets the transaction-local ktiro.tenant setting
// that the row-level security policies compare with, so fn sees and writes only that tenant's rows. The transaction
// commits if fn returns nil and rolls back otherwise. The setting ends with the transaction, so a pooled connection
// never carries one tenant into the next use.
func (db *DB) WithTenant(ctx context.Context, tenantID uuid.UUID, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return errors.New("store: WithTenant needs a tenant id")
	}
	return pgx.BeginFunc(ctx, db.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('ktiro.tenant', $1, true)`, tenantID.String()); err != nil {
			return fmt.Errorf("store: setting tenant: %w", err)
		}
		return fn(ctx, tx)
	})
}

// isUniqueViolation reports whether err is a PostgreSQL unique_violation.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// notFound maps pgx.ErrNoRows to ErrNotFound and wraps anything else with what.
func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("store: %s: %w", what, ErrNotFound)
	}
	return fmt.Errorf("store: %s: %w", what, err)
}
