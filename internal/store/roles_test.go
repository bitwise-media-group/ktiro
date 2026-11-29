// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// tenantTables are the tables under row-level security: every table but tenants.
var tenantTables = []string{"subjects", "subject_keys", "intents_projection", "outbox", "leases"}

func pgCode(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Code
	}
	return ""
}

func TestBootstrapRolesAreUnprivileged(t *testing.T) {
	needDB(t)
	rows, err := admin.Query(context.Background(),
		`SELECT rolname, rolcanlogin, rolsuper OR rolcreatedb OR rolcreaterole OR rolbypassrls OR rolreplication
		 FROM pg_roles WHERE rolname IN ('ktiro_migrator', 'ktiro_app') ORDER BY rolname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var name string
		var login, privileged bool
		if err := rows.Scan(&name, &login, &privileged); err != nil {
			t.Fatal(err)
		}
		n++
		if !login || privileged {
			t.Errorf("%s: login %v, privileged %v", name, login, privileged)
		}
	}
	if n != 2 {
		t.Errorf("found %d of the two roles", n)
	}
}

func TestAppRoleOwnsNothing(t *testing.T) {
	needDB(t)
	var n int
	err := adminIn(t, testDatabase).QueryRow(context.Background(),
		`SELECT count(*) FROM pg_class c JOIN pg_roles r ON r.oid = c.relowner WHERE r.rolname = 'ktiro_app'`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("ktiro_app owns %d relations", n)
	}
}

func TestAppRoleCannotCreateTables(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`CREATE TABLE app_made (id int)`,
		`CREATE TABLE public.app_made (id int)`,
		`CREATE SCHEMA app_schema`,
	} {
		if _, err := testDB.Pool().Exec(ctx, stmt); pgCode(err) != "42501" {
			t.Errorf("%s: err = %v, want insufficient_privilege", stmt, err)
		}
	}
}

func TestAppRoleCannotDisableRowLevelSecurity(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	for _, table := range tenantTables {
		for _, stmt := range []string{
			`ALTER TABLE ` + table + ` DISABLE ROW LEVEL SECURITY`,
			`ALTER TABLE ` + table + ` NO FORCE ROW LEVEL SECURITY`,
			`DROP POLICY tenant_isolation ON ` + table,
			`CREATE POLICY open_door ON ` + table + ` USING (true)`,
		} {
			if _, err := testDB.Pool().Exec(ctx, stmt); pgCode(err) != "42501" {
				t.Errorf("%s: err = %v, want insufficient_privilege (must be owner)", stmt, err)
			}
		}
	}
	// The migration history belongs to the migrator alone.
	if _, err := testDB.Pool().Exec(ctx, `SELECT * FROM goose_db_version`); pgCode(err) != "42501" {
		t.Errorf("reading goose_db_version: err = %v, want insufficient_privilege", err)
	}
	// Tenants is readable and insertable, nothing more.
	if _, err := testDB.Pool().Exec(ctx, `DELETE FROM tenants`); pgCode(err) != "42501" {
		t.Errorf("deleting tenants: err = %v, want insufficient_privilege", err)
	}
}

func TestRowLevelSecurityIsForcedOnEveryTenantTable(t *testing.T) {
	needDB(t)
	rows, err := adminIn(t, testDatabase).Query(context.Background(),
		`SELECT relname, relrowsecurity, relforcerowsecurity FROM pg_class
		 WHERE relnamespace = 'public'::regnamespace AND relkind = 'r' AND relname <> 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name string
		var enabled, forced bool
		if err := rows.Scan(&name, &enabled, &forced); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
		if name == "tenants" {
			if enabled {
				t.Error("tenants has row-level security; the registry is deliberately outside it")
			}
			continue
		}
		if !enabled || !forced {
			t.Errorf("%s: row-level security enabled %v, forced %v", name, enabled, forced)
		}
	}
	for _, table := range tenantTables {
		if !seen[table] {
			t.Errorf("table %s is missing", table)
		}
	}
}

func TestOpenRefusesPrivilegedRole(t *testing.T) {
	needDB(t)
	cfg := baseConfig(testDatabase)
	cfg.Auth = Auth{User: adminUser, Password: adminPassword}
	if _, err := Open(context.Background(), cfg); !errors.Is(err, ErrPrivilegedRole) {
		t.Errorf("Open as superuser: err = %v, want ErrPrivilegedRole", err)
	}
}

func TestOpenWrongPassword(t *testing.T) {
	needDB(t)
	cfg := baseConfig(testDatabase)
	cfg.Auth = Auth{User: "ktiro_app", Password: "wrong"}
	_, err := Open(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "password authentication failed") {
		t.Errorf("Open with a wrong password: err = %v", err)
	}
}

func TestOnlyKtiroRolesCanConnect(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	const stranger, password = "ktiro_stranger", "stranger-secret"
	if _, err := admin.Exec(ctx, `DROP ROLE IF EXISTS `+stranger); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE ROLE `+stranger+` LOGIN PASSWORD '`+password+`'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), `DROP ROLE IF EXISTS `+stranger) })

	cfg := baseConfig(testDatabase)
	cfg.Auth = Auth{User: stranger, Password: password}
	if _, err := Open(ctx, cfg); pgCode(err) != "42501" {
		t.Errorf("connecting as an unrelated LOGIN role: err = %v, want insufficient_privilege", err)
	}
	// The same role still reaches a database the migrations have not locked down, so the refusal is the grant's.
	cfg.Name = "postgres"
	db, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("connecting to postgres as %s: %v", stranger, err)
	}
	db.Close()
	// Both ktiro roles connect.
	for _, c := range []Config{appConfig(testDatabase), migratorConfig(testDatabase)} {
		p := rawPool(t, c)
		if err := p.Ping(ctx); err != nil {
			t.Errorf("%s: %v", c.Auth.User, err)
		}
	}
}
