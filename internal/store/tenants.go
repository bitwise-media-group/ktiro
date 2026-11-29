// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Tenant is a row of the tenant registry.
type Tenant struct {
	// ID is the tenant id that every tenant-owned row carries.
	ID uuid.UUID
	// Slug is the tenant's DNS-label name, as in its Tenant resource.
	Slug string
	// CreatedAt is when the tenant was registered.
	CreatedAt time.Time
}

// Tenants is the repository over the tenant registry. The registry has no row-level security: it is how a tenant is
// found before there is a tenant context.
type Tenants struct {
	db *DB
}

// Tenants returns the tenant registry repository.
func (db *DB) Tenants() Tenants {
	return Tenants{db: db}
}

const tenantColumns = `id, slug, created_at`

// Create registers a tenant with slug and returns it. A taken slug is [ErrAlreadyExists].
func (r Tenants) Create(ctx context.Context, slug string) (Tenant, error) {
	var t Tenant
	err := r.db.pool.QueryRow(ctx,
		`INSERT INTO tenants (slug) VALUES ($1) RETURNING `+tenantColumns, slug,
	).Scan(&t.ID, &t.Slug, &t.CreatedAt)
	if isUniqueViolation(err) {
		return Tenant{}, fmt.Errorf("store: tenant %q: %w", slug, ErrAlreadyExists)
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("store: creating tenant %q: %w", slug, err)
	}
	return t, nil
}

// GetBySlug returns the tenant named slug, or [ErrNotFound].
func (r Tenants) GetBySlug(ctx context.Context, slug string) (Tenant, error) {
	var t Tenant
	err := r.db.pool.QueryRow(ctx,
		`SELECT `+tenantColumns+` FROM tenants WHERE slug = $1`, slug,
	).Scan(&t.ID, &t.Slug, &t.CreatedAt)
	if err != nil {
		return Tenant{}, notFound(err, fmt.Sprintf("tenant %q", slug))
	}
	return t, nil
}
