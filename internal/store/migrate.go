// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/bitwise-media-group/ktiro/migrations"
)

// Migrate applies every pending migration in [migrations.FS], connected to cfg as the migrator role (cfg is read
// under [MigratorEnvPrefix]). It holds a PostgreSQL session advisory lock for the whole run, so replicas starting
// together apply each migration once: the others wait for the lock, then find nothing pending. Each migration runs in
// its own transaction.
func Migrate(ctx context.Context, cfg Config) error {
	pool, err := newPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }()

	// Poll for the lock every second for up to five minutes: a replica that loses the race waits about as long as
	// the winner takes, rather than goose's default five-second steps.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("store: migration lock: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("store: loading migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("store: migrating: %w", err)
	}
	return nil
}
