// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"io/fs"
	"sync"
	"testing"

	"github.com/bitwise-media-group/ktiro/migrations"
)

func migrationCount(t *testing.T) int64 {
	t.Helper()
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	return int64(len(names))
}

// assertMigrated checks database is at the latest migration and that the migrator owns every table in it.
func assertMigrated(t *testing.T, database string) {
	t.Helper()
	ctx := context.Background()
	a := adminIn(t, database)
	var version, applies int64
	err := a.QueryRow(ctx,
		`SELECT max(version_id), count(*) FILTER (WHERE version_id > 0) FROM goose_db_version`).Scan(&version, &applies)
	if err != nil {
		t.Fatal(err)
	}
	if want := migrationCount(t); version != want || applies != want {
		t.Errorf("%s: version %d after %d applies, want %d once each", database, version, applies, want)
	}
	rows, err := a.Query(ctx, `SELECT tablename, tableowner FROM pg_tables WHERE schemaname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table, owner string
		if err := rows.Scan(&table, &owner); err != nil {
			t.Fatal(err)
		}
		if owner != "ktiro_migrator" {
			t.Errorf("%s: table %s is owned by %s, want ktiro_migrator", database, table, owner)
		}
	}
}

func TestMigrateAppliesAsMigrator(t *testing.T) {
	needDB(t)
	// TestMain migrated testDatabase; running again finds nothing pending.
	if err := Migrate(context.Background(), migratorConfig(testDatabase)); err != nil {
		t.Fatal(err)
	}
	assertMigrated(t, testDatabase)
}

func TestMigrateConcurrently(t *testing.T) {
	needDB(t)
	const database = "ktiro_concurrent"
	if err := bootstrap(context.Background(), database); err != nil {
		t.Fatal(err)
	}
	// Replicas starting together: the advisory lock lets one apply and the others find nothing left to do.
	const replicas = 4
	var wg sync.WaitGroup
	errs := make([]error, replicas)
	for i := range replicas {
		wg.Go(func() { errs[i] = Migrate(context.Background(), migratorConfig(database)) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("replica %d: %v", i, err)
		}
	}
	assertMigrated(t, database)
}
