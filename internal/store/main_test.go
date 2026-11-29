// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres/v2"
	"github.com/jackc/pgx/v5/pgxpool"
)

// One PostgreSQL 17 instance serves the whole package. TestMain plays the provisioner (it creates the two roles and
// the ktiro database, as CNPG managed roles and a Database resource would), then migrates as the migrator and opens
// the application pool that the tests share.
var (
	pgPort       uint16
	skipDBReason string

	admin  *pgxpool.Pool // the embedded superuser, standing in for the provisioner and for test assertions
	testDB *DB           // ktiro_app, through Open

	appPasswordFile string
)

const (
	adminUser        = "postgres"
	adminPassword    = "postgres"
	migratorPassword = "migrator-secret"
	appPassword      = "app secret with 'quotes' and \\ backslash"
	testDatabase     = "ktiro"
)

func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "ktiro-store-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()

	pg, err := startPostgres(dir)
	if err != nil {
		// Without CI, a machine that cannot download or run PostgreSQL still runs the unit tests and skips the rest.
		// In CI a missing database is a failure, never a silent skip.
		if os.Getenv("CI") != "" {
			fmt.Fprintf(os.Stderr, "store: embedded PostgreSQL did not start: %v\n", err)
			return 1
		}
		// The usual cause is a sandbox that forbids SysV shared memory (macOS Seatbelt refuses shmget), which
		// PostgreSQL needs even for initdb.
		skipDBReason = fmt.Sprintf("embedded PostgreSQL did not start; a sandbox that forbids SysV shared memory "+
			"is the usual cause (set CI=1 to make this fatal): %v", err)
		fmt.Fprintln(os.Stderr, "store: "+skipDBReason)
		return m.Run()
	}
	defer func() { _ = pg.Stop() }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := setupDatabase(ctx, dir); err != nil {
		fmt.Fprintf(os.Stderr, "store: setting up the test database: %v\n", err)
		return 1
	}
	defer admin.Close()
	defer testDB.Close()
	return m.Run()
}

func startPostgres(dir string) (*embeddedpostgres.EmbeddedPostgres, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	pgPort = port
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = dir
	}
	var log bytes.Buffer
	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V17).
		Port(uint32(port)).
		Username(adminUser).
		Password(adminPassword).
		Database("postgres").
		RuntimePath(filepath.Join(dir, "runtime")).
		DataPath(filepath.Join(dir, "data")).
		CachePath(filepath.Join(cache, "embedded-postgres-go")).
		StartTimeout(2 * time.Minute).
		Logger(&log))
	if err := pg.Start(); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, log.String())
	}
	return pg, nil
}

func freePort() (uint16, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return uint16(l.Addr().(*net.TCPAddr).Port), nil
}

// setupDatabase bootstraps roles and the database like the provisioner, migrates, and opens the app pool.
func setupDatabase(ctx context.Context, dir string) error {
	var err error
	admin, err = pgxpool.New(ctx, fmt.Sprintf(
		"host=127.0.0.1 port=%d dbname=postgres user=%s password=%s sslmode=disable", pgPort, adminUser, adminPassword))
	if err != nil {
		return err
	}
	if err := bootstrap(ctx, testDatabase); err != nil {
		return err
	}
	if err := Migrate(ctx, migratorConfig(testDatabase)); err != nil {
		return err
	}
	appPasswordFile = filepath.Join(dir, "app-password")
	// A trailing newline, as a mounted Secret often has; the connector trims it.
	if err := os.WriteFile(appPasswordFile, []byte(appPassword+"\n"), 0o600); err != nil {
		return err
	}
	testDB, err = Open(ctx, appConfig(testDatabase))
	return err
}

// bootstrap is what the provisioner does: two LOGIN roles with no special attributes, and a database owned by the
// migrator. It is idempotent across databases because roles are cluster-wide.
func bootstrap(ctx context.Context, database string) error {
	stmts := []string{
		fmt.Sprintf(`DO $$ BEGIN
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ktiro_migrator') THEN
				CREATE ROLE ktiro_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '%s';
			END IF;
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'ktiro_app') THEN
				CREATE ROLE ktiro_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '%s';
			END IF;
		END $$`, migratorPassword, sqlQuote(appPassword)),
		fmt.Sprintf(`CREATE DATABASE %s OWNER ktiro_migrator`, database),
	}
	for _, s := range stmts {
		if _, err := admin.Exec(ctx, s); err != nil {
			return fmt.Errorf("bootstrap: %w", err)
		}
	}
	return nil
}

func sqlQuote(s string) string {
	return string(bytes.ReplaceAll([]byte(s), []byte("'"), []byte("''")))
}

func baseConfig(database string) Config {
	return Config{Host: "127.0.0.1", Port: pgPort, Name: database, SSLMode: "disable"}
}

func migratorConfig(database string) Config {
	c := baseConfig(database)
	c.Auth = Auth{Mode: AuthPassword, User: "ktiro_migrator", Password: migratorPassword}
	return c
}

func appConfig(database string) Config {
	c := baseConfig(database)
	c.Auth = Auth{Mode: AuthPassword, User: "ktiro_app", PasswordFile: appPasswordFile}
	return c
}

// needDB skips t when the embedded database could not start outside CI.
func needDB(t *testing.T) {
	t.Helper()
	if skipDBReason != "" {
		t.Skip(skipDBReason)
	}
}

// adminIn opens a superuser pool on database, for assertions the app role may not make.
func adminIn(t *testing.T, database string) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), fmt.Sprintf(
		"host=127.0.0.1 port=%d dbname=%s user=%s password=%s sslmode=disable",
		pgPort, database, adminUser, adminPassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// rawPool opens a pool as cfg's role without Open's privilege check.
func rawPool(t *testing.T, cfg Config) *pgxpool.Pool {
	t.Helper()
	p, err := newPool(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// newTenant registers a tenant with a slug unique to this run.
func newTenant(t *testing.T, name string) Tenant {
	t.Helper()
	slug := fmt.Sprintf("%s-%d", name, time.Now().UnixNano())
	tn, err := testDB.Tenants().Create(context.Background(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return tn
}
