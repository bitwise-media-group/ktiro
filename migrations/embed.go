// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package migrations embeds ktiro's goose SQL migrations so the binary carries its own schema.
//
// The files live at the repository root, rather than under internal/store, because go:embed cannot reach a parent
// directory and the migrations are reviewed as SQL on their own. internal/store runs them at start-up with
// [github.com/pressly/goose/v3] under a PostgreSQL advisory lock, connected as the migrator role.
//
// Rules for every migration:
//
//   - Portable SQL only: it must run on CloudNativePG, Cloud SQL and RDS as a non-superuser, so no CREATE EXTENSION and
//     no provider-only features. gen_random_uuid() is core since PostgreSQL 13.
//   - Every table that holds tenant data has a tenant_id column, ENABLE and FORCE ROW LEVEL SECURITY, and the
//     tenant_isolation policy comparing tenant_id with current_tenant().
//   - Grants are explicit and per object: there are no default privileges, so a new table or sequence is invisible to
//     ktiro_app until its migration grants on it.
package migrations

import "embed"

// FS holds the goose migrations, one NNNNN_name.sql file per version, at the root of the file system.
//
//go:embed *.sql
var FS embed.FS
