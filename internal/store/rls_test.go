// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// seedTenant writes one row for tenantID into every tenant table through the repositories, and returns the subject.
func seedTenant(t *testing.T, tenantID uuid.UUID) Subject {
	t.Helper()
	ctx := context.Background()
	s, err := testDB.Subjects().Create(ctx, Subject{TenantID: tenantID, Kind: SubjectPerson, ProfileCiphertext: []byte{1}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = testDB.SubjectKeys().Put(ctx, SubjectKey{
		TenantID: tenantID.String(), SubjectID: s.ID, KEKURI: "fake-kms://k", KEKVersion: "1", Keyset: []byte{2},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = testDB.Outbox().Enqueue(ctx, OutboxEntry{
		TenantID: tenantID, Repo: "o/r", Branch: "main", Message: "m", Files: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testDB.Leases().Acquire(ctx, tenantID, "INT-1", "build", "h", time.Hour); err != nil {
		t.Fatal(err)
	}
	err = testDB.WithTenant(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO intents_projection (tenant_id, intent_id, slug, title, kind, phase, repo_commit, record)
			 VALUES ($1, 'INT-1', 'one', 'One', 'feature', 'build', 'abc', '{}')`, tenantID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func countAll(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, table string) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n)
	return n, err
}

func TestRowLevelSecurityIsolatesTenants(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	a, b := newTenant(t, "rls-a"), newTenant(t, "rls-b")
	seedTenant(t, a.ID)
	subjectB := seedTenant(t, b.ID)

	for _, table := range tenantTables {
		t.Run(table, func(t *testing.T) {
			err := testDB.WithTenant(ctx, a.ID, func(ctx context.Context, tx pgx.Tx) error {
				var mine, theirs int
				err := tx.QueryRow(ctx,
					`SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FILTER (WHERE tenant_id <> $1) FROM `+table,
					a.ID).Scan(&mine, &theirs)
				if err != nil {
					return err
				}
				if mine != 1 || theirs != 0 {
					t.Errorf("tenant A sees %d own and %d other rows, want 1 and 0", mine, theirs)
				}
				// Updates and deletes aimed at B's rows find nothing.
				for _, stmt := range []string{
					`UPDATE ` + table + ` SET tenant_id = tenant_id WHERE tenant_id = $1`,
					`DELETE FROM ` + table + ` WHERE tenant_id = $1`,
				} {
					tag, err := tx.Exec(ctx, stmt, b.ID)
					if err != nil {
						return err
					}
					if tag.RowsAffected() != 0 {
						t.Errorf("%s touched %d of tenant B's rows", stmt, tag.RowsAffected())
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			// Moving A's own row to B is refused by WITH CHECK, and rolls the transaction back.
			err = testDB.WithTenant(ctx, a.ID, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE `+table+` SET tenant_id = $1`, b.ID)
				return err
			})
			if pgCode(err) != "42501" {
				t.Errorf("moving a row to tenant B: err = %v, want a row-level security violation", err)
			}

			// B's row is untouched.
			err = testDB.WithTenant(ctx, b.ID, func(ctx context.Context, tx pgx.Tx) error {
				n, err := countAll(ctx, tx, table)
				if err == nil && n != 1 {
					t.Errorf("tenant B has %d rows, want 1", n)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}

	// Writing a row for B while acting as A is refused.
	err := testDB.WithTenant(ctx, a.ID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO leases (tenant_id, intent_id, phase, holder, expires_at) VALUES ($1, 'X', 'p', 'h', now())`,
			b.ID)
		return err
	})
	if pgCode(err) != "42501" {
		t.Errorf("inserting for tenant B as A: err = %v, want a row-level security violation", err)
	}

	// The repositories see the same boundary.
	if _, err := testDB.Subjects().Get(ctx, a.ID, subjectB.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Subjects.Get across tenants: err = %v, want ErrNotFound", err)
	}
	if _, err := testDB.SubjectKeys().Get(ctx, a.ID, subjectB.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("SubjectKeys.Get across tenants: err = %v, want ErrNotFound", err)
	}
	if err := testDB.Subjects().MarkShredded(ctx, a.ID, subjectB.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("MarkShredded across tenants: err = %v, want ErrNotFound", err)
	}
	if err := testDB.Subjects().UpdateProfile(ctx, a.ID, subjectB.ID, []byte{9}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateProfile across tenants: err = %v, want ErrNotFound", err)
	}
	// A key claiming tenant A for B's subject fails the composite foreign key, invisible to A.
	_, err = testDB.SubjectKeys().Put(ctx, SubjectKey{
		TenantID: a.ID.String(), SubjectID: subjectB.ID, KEKURI: "fake-kms://k", KEKVersion: "1", Keyset: []byte{3},
	})
	if err == nil {
		t.Error("putting a key under tenant A for tenant B's subject succeeded")
	}
	if _, err := testDB.SubjectKeys().Get(ctx, b.ID, subjectB.ID); err != nil {
		t.Errorf("tenant B's key after A's attempts: %v", err)
	}
}

func TestNoTenantSeesNoRows(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	seedTenant(t, newTenant(t, "rls-none").ID)

	// A pool of its own, so the first check runs on a session that has never seen the setting.
	conn, err := rawPool(t, appConfig(testDatabase)).Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	check := func(when string) {
		for _, table := range tenantTables {
			n, err := countAll(ctx, conn, table)
			if err != nil {
				t.Errorf("%s, %s: %v (want zero rows, not an error)", when, table, err)
			} else if n != 0 {
				t.Errorf("%s, %s: %d rows visible, want 0", when, table, n)
			}
		}
	}
	// A connection that has never set the tenant: current_setting(..., true) is NULL.
	check("never set")
	// A connection that has: after the transaction the setting reads back as '', which must not raise.
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('ktiro.tenant', $1, true)`, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var setting *string
	if err := conn.QueryRow(ctx, `SELECT current_setting('ktiro.tenant', true)`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != nil && *setting != "" {
		t.Fatalf("setting leaked past its transaction: %q", *setting)
	}
	check("set in an earlier transaction")

	// FORCE ROW LEVEL SECURITY holds the owner to the same rule.
	migrator := rawPool(t, migratorConfig(testDatabase))
	for _, table := range tenantTables {
		if n, err := countAll(ctx, migrator, table); err != nil || n != 0 {
			t.Errorf("migrator without a tenant, %s: %d rows, err %v; want 0", table, n, err)
		}
	}
}

func TestWithTenantRejectsNilTenant(t *testing.T) {
	needDB(t)
	err := testDB.WithTenant(context.Background(), uuid.Nil, func(context.Context, pgx.Tx) error {
		t.Error("fn ran without a tenant")
		return nil
	})
	if err == nil {
		t.Error("WithTenant(uuid.Nil) succeeded")
	}
}

func TestWithTenantRollsBackOnError(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "rollback")
	boom := errors.New("boom")
	err := testDB.WithTenant(ctx, tn.ID, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO leases (tenant_id, intent_id, phase, holder, expires_at) VALUES ($1, 'X', 'p', 'h', now())`,
			tn.ID); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	err = testDB.WithTenant(ctx, tn.ID, func(ctx context.Context, tx pgx.Tx) error {
		n, err := countAll(ctx, tx, "leases")
		if err == nil && n != 0 {
			t.Errorf("%d leases after rollback", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
