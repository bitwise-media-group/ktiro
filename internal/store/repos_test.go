// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestTenants(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	slug := fmt.Sprintf("tenants-%d", time.Now().UnixNano())
	created, err := testDB.Tenants().Create(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	if created.Slug != slug || created.CreatedAt.IsZero() {
		t.Errorf("created %+v", created)
	}
	got, err := testDB.Tenants().GetBySlug(ctx, slug)
	if err != nil || got != created {
		t.Errorf("GetBySlug = %+v, %v; want %+v", got, err, created)
	}
	if _, err := testDB.Tenants().Create(ctx, slug); !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("duplicate slug: err = %v, want ErrAlreadyExists", err)
	}
	if _, err := testDB.Tenants().GetBySlug(ctx, "no-such-tenant"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing slug: err = %v, want ErrNotFound", err)
	}
	for _, bad := range []string{"", "Upper", "-lead", "trail-", "under_score"} {
		if _, err := testDB.Tenants().Create(ctx, bad); err == nil {
			t.Errorf("Create(%q) succeeded; a slug is a DNS label", bad)
		}
	}
}

// wantErr fails t unless err is target.
func wantErr(t *testing.T, err, target error, what string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("%s: err = %v, want %v", what, err, target)
	}
}

func newSubject(t *testing.T, tn Tenant) string {
	t.Helper()
	s, err := testDB.Subjects().Create(context.Background(), Subject{TenantID: tn.ID, Kind: SubjectPerson})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func testKey(tn Tenant, subjectID, version, keyset string) SubjectKey {
	return SubjectKey{
		TenantID: tn.ID.String(), SubjectID: subjectID, KEKURI: "fake-kms://t", KEKVersion: version,
		Keyset: []byte(keyset),
	}
}

func TestSubjectsCreate(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "subjects")
	subjects := testDB.Subjects()

	s, err := subjects.Create(ctx, Subject{TenantID: tn.ID, Kind: SubjectPerson})
	if err != nil {
		t.Fatal(err)
	}
	if !ValidSubjectID(s.ID) || s.TenantID != tn.ID || s.ProfileCiphertext != nil || s.ShreddedAt != nil {
		t.Errorf("created %+v", s)
	}
	_, err = subjects.Create(ctx, Subject{ID: s.ID, TenantID: tn.ID, Kind: SubjectPerson})
	wantErr(t, err, ErrAlreadyExists, "duplicate id")
	if _, err := subjects.Create(ctx, Subject{ID: "person-1", TenantID: tn.ID, Kind: SubjectPerson}); err == nil {
		t.Error("an id without the sub_ ULID form was accepted")
	}
	if _, err := subjects.Create(ctx, Subject{TenantID: tn.ID, Kind: "robot"}); err == nil {
		t.Error("an unknown kind was accepted")
	}
	if _, err := subjects.Create(ctx, Subject{TenantID: tn.ID, Kind: SubjectTenant}); err != nil {
		t.Fatal(err)
	}
	_, err = subjects.Create(ctx, Subject{TenantID: tn.ID, Kind: SubjectTenant})
	wantErr(t, err, ErrAlreadyExists, "a second tenant subject")
	_, err = subjects.Get(ctx, tn.ID, NewSubjectID())
	wantErr(t, err, ErrNotFound, "missing subject")
}

func TestSubjectsUpdateAndShred(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "shred")
	subjects := testDB.Subjects()
	id := newSubject(t, tn)

	if err := subjects.UpdateProfile(ctx, tn.ID, id, []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	got, err := subjects.Get(ctx, tn.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.ProfileCiphertext) != "ciphertext" || got.UpdatedAt.Before(got.CreatedAt) {
		t.Errorf("after update %+v", got)
	}
	if _, err := testDB.SubjectKeys().Put(ctx, testKey(tn, id, "1", "dek")); err != nil {
		t.Fatal(err)
	}

	if err := subjects.MarkShredded(ctx, tn.ID, id); err != nil {
		t.Fatal(err)
	}
	got, err = subjects.Get(ctx, tn.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.ShreddedAt == nil || got.ProfileCiphertext != nil {
		t.Errorf("after shred %+v", got)
	}
	_, err = testDB.SubjectKeys().Get(ctx, tn.ID, id)
	wantErr(t, err, ErrNotFound, "key after shred")
	wantErr(t, subjects.UpdateProfile(ctx, tn.ID, id, []byte("again")), ErrShredded, "update after shred")
	if err := subjects.MarkShredded(ctx, tn.ID, id); err != nil {
		t.Errorf("second shred: %v", err)
	}
	_, err = testDB.SubjectKeys().Put(ctx, testKey(tn, id, "1", "back"))
	wantErr(t, err, ErrShredded, "putting a key after shred")
	wantErr(t, subjects.MarkShredded(ctx, tn.ID, NewSubjectID()), ErrNotFound, "shredding a missing subject")
}

func TestSubjectKeysPutAndGet(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "keys")
	keys := testDB.SubjectKeys()
	id := newSubject(t, tn)

	_, err := keys.Put(ctx, testKey(tn, NewSubjectID(), "1", "x"))
	wantErr(t, err, ErrNotFound, "key for a missing subject")
	if _, err := keys.Put(ctx, SubjectKey{TenantID: "not-a-uuid", SubjectID: id}); err == nil {
		t.Error("a malformed tenant id was accepted")
	}
	put, err := keys.Put(ctx, testKey(tn, id, "1", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if put.Generation != 1 || put.TenantID != tn.ID.String() || put.RewrappedAt != nil || put.RotatedAt != nil {
		t.Errorf("first put %+v", put)
	}
	got, err := keys.Get(ctx, tn.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.KEKURI != "fake-kms://t" || got.KEKVersion != "1" || !bytes.Equal(got.Keyset, []byte("a")) ||
		got.Generation != 1 {
		t.Errorf("Get = %+v", got)
	}

	if err := keys.Delete(ctx, tn.ID, id); err != nil {
		t.Fatal(err)
	}
	_, err = keys.Get(ctx, tn.ID, id)
	wantErr(t, err, ErrNotFound, "after delete")
	if err := keys.Delete(ctx, tn.ID, id); err != nil {
		t.Errorf("second delete: %v", err)
	}
	// A conditional put cannot recreate a deleted key.
	_, err = keys.Put(ctx, got)
	wantErr(t, err, ErrConflict, "conditional put after delete")
}

func TestSubjectKeysGenerations(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "keys-gen")
	keys := testDB.SubjectKeys()
	id := newSubject(t, tn)
	first, err := keys.Put(ctx, testKey(tn, id, "1", "a"))
	if err != nil {
		t.Fatal(err)
	}

	// A rewrap: new KEK version, conditional on the generation read.
	rewrap := first
	rewrap.KEKVersion, rewrap.Keyset = "2", []byte("a-under-2")
	rewrapped, err := keys.Put(ctx, rewrap)
	if err != nil {
		t.Fatal(err)
	}
	if rewrapped.Generation != 2 || rewrapped.RewrappedAt == nil || rewrapped.RotatedAt != nil {
		t.Errorf("after rewrap %+v", rewrapped)
	}
	// A writer still holding generation 1 loses, rather than undoing the rewrap.
	stale := first
	stale.Keyset = []byte("rotated-from-stale")
	_, err = keys.Put(ctx, stale)
	wantErr(t, err, ErrConflict, "stale put")
	// A rotation: same KEK version, new keyset.
	rotate := rewrapped
	rotate.Keyset = []byte("a+b-under-2")
	rotated, err := keys.Put(ctx, rotate)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Generation != 3 || rotated.RotatedAt == nil || !rotated.RewrappedAt.Equal(*rewrapped.RewrappedAt) {
		t.Errorf("after rotation %+v", rotated)
	}
	// Generation zero overwrites unconditionally.
	if out, err := keys.Put(ctx, testKey(tn, id, "2", "blind")); err != nil || out.Generation != 4 {
		t.Errorf("unconditional put: %+v, %v", out, err)
	}
}

func TestSubjectKeysListForRewrap(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "keys-rewrap")
	keys := testDB.SubjectKeys()
	current := newSubject(t, tn)
	if _, err := keys.Put(ctx, testKey(tn, current, "2", "current")); err != nil {
		t.Fatal(err)
	}
	old := []string{newSubject(t, tn), newSubject(t, tn), newSubject(t, tn)}
	for _, sid := range old {
		if _, err := keys.Put(ctx, testKey(tn, sid, "1", sid)); err != nil {
			t.Fatal(err)
		}
	}

	page, err := keys.ListForRewrap(ctx, tn.ID, "2", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 2 || page[0].SubjectID != old[0] || page[1].SubjectID != old[1] {
		t.Fatalf("first page %+v", page)
	}
	for _, key := range page {
		key.KEKVersion = "2"
		if _, err := keys.Put(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	page, err = keys.ListForRewrap(ctx, tn.ID, "2", 2)
	if err != nil || len(page) != 1 || page[0].SubjectID != old[2] {
		t.Errorf("second page %+v, %v", page, err)
	}
	if page, err := keys.ListForRewrap(ctx, tn.ID, "2", 0); err != nil || page != nil {
		t.Errorf("limit 0: %+v, %v", page, err)
	}
}

func enqueue(t *testing.T, tn Tenant, n int) {
	t.Helper()
	for i := range n {
		_, err := testDB.Outbox().Enqueue(context.Background(), OutboxEntry{
			TenantID: tn.ID, Repo: "bitwise-media-group/ktiro-intents", Branch: "main",
			Message: fmt.Sprintf("commit %d", i), Files: json.RawMessage(fmt.Sprintf(`{"intents/%d.md":"x"}`, i)),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestOutboxClaimIsExclusive(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "outbox")
	const entries, workers = 40, 4
	enqueue(t, tn, entries)

	var mu sync.Mutex
	claimed := map[int64]int{}
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				e, err := testDB.Outbox().Claim(ctx, tn.ID, 0)
				if errors.Is(err, ErrNotFound) {
					return
				}
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				claimed[e.ID]++
				mu.Unlock()
				if err := testDB.Outbox().MarkSent(ctx, e, fmt.Sprintf("sha-%d", e.ID)); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if len(claimed) != entries {
		t.Errorf("%d entries claimed, want %d", len(claimed), entries)
	}
	for id, n := range claimed {
		if n != 1 {
			t.Errorf("entry %d claimed %d times", id, n)
		}
	}
}

func TestOutboxClaimSkipsLockedRows(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "outbox-skip")
	enqueue(t, tn, 2)

	// Hold the first claim open in one transaction while a second claimer runs. It must take the next entry
	// straight away, not wait on the locked one.
	err := testDB.WithTenant(ctx, tn.ID, func(ctx context.Context, tx pgx.Tx) error {
		first, err := claimOutbox(ctx, tx, 0)
		if err != nil {
			return err
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		second, err := testDB.Outbox().Claim(wait, tn.ID, 0)
		if err != nil {
			return fmt.Errorf("second claimer: %w", err)
		}
		if second.ID == first.ID {
			t.Errorf("both claimers got entry %d", first.ID)
		}
		if _, err := testDB.Outbox().Claim(wait, tn.ID, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("third claimer: err = %v, want ErrNotFound", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOutboxRetry(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "outbox-retry")
	outbox := testDB.Outbox()
	if _, err := outbox.Enqueue(ctx, OutboxEntry{TenantID: tn.ID, Repo: "o/r", Branch: "b", Message: "m"}); err == nil {
		t.Error("an entry without files was accepted")
	}
	enqueue(t, tn, 1)

	e, err := outbox.Claim(ctx, tn.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if e.State != OutboxSending || e.Attempts != 1 || e.ClaimedAt == nil {
		t.Errorf("claimed %+v", e)
	}
	// A retry puts it back, but not before its time.
	if err := outbox.MarkFailed(ctx, e, "push rejected", time.Hour); err != nil {
		t.Fatal(err)
	}
	_, err = outbox.Claim(ctx, tn.ID, 0)
	wantErr(t, err, ErrNotFound, "claim before not_before")
	wantErr(t, outbox.MarkSent(ctx, e, "sha"), ErrConflict, "settling an unclaimed entry")
	err = testDB.WithTenant(ctx, tn.ID, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE outbox SET not_before = now() WHERE id = $1`, e.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	again, err := outbox.Claim(ctx, tn.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != e.ID || again.Attempts != 2 || again.LastError != "push rejected" {
		t.Errorf("retried %+v", again)
	}
	// Retry zero gives up for good.
	if err := outbox.MarkFailed(ctx, again, "gave up", 0); err != nil {
		t.Fatal(err)
	}
	err = testDB.WithTenant(ctx, tn.ID, func(ctx context.Context, tx pgx.Tx) error {
		final, err := scanOutboxEntry(tx.QueryRow(ctx, `SELECT `+outboxColumns+` FROM outbox WHERE id = $1`, e.ID))
		if err == nil && (final.State != OutboxFailed || final.LastError != "gave up" || final.CommitSHA != "") {
			t.Errorf("final %+v", final)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = outbox.Claim(ctx, tn.ID, time.Nanosecond)
	wantErr(t, err, ErrNotFound, "claiming a failed entry")
}

func TestOutboxReclaimsStaleClaims(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "outbox-stale")
	outbox := testDB.Outbox()
	enqueue(t, tn, 1)

	// A worker that dies mid-push leaves the entry sending; after staleAfter another claim takes it over, and the
	// first worker's late settle is refused.
	dead, err := outbox.Claim(ctx, tn.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = outbox.Claim(ctx, tn.ID, time.Hour)
	wantErr(t, err, ErrNotFound, "reclaiming a fresh claim")
	time.Sleep(50 * time.Millisecond)
	taken, err := outbox.Claim(ctx, tn.ID, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if taken.ID != dead.ID || taken.Attempts != dead.Attempts+1 {
		t.Errorf("reclaimed %+v after %+v", taken, dead)
	}
	wantErr(t, outbox.MarkSent(ctx, dead, "late"), ErrConflict, "late settle by the dead worker")
	if err := outbox.MarkSent(ctx, taken, "abc123"); err != nil {
		t.Fatal(err)
	}
}

func TestLeases(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "leases")
	leases := testDB.Leases()
	const ttl = 300 * time.Millisecond

	l, err := leases.Acquire(ctx, tn.ID, "INT-7", "build", "alice", ttl)
	if err != nil {
		t.Fatal(err)
	}
	if l.Holder != "alice" || l.Phase != "build" || l.TenantID != tn.ID {
		t.Errorf("acquired %+v", l)
	}
	if _, err := leases.Acquire(ctx, tn.ID, "INT-7", "build", "bob", ttl); !errors.Is(err, ErrLeaseHeld) {
		t.Errorf("acquiring a held lease: err = %v, want ErrLeaseHeld", err)
	}
	// The holder may acquire again, which moves the phase on.
	if again, err := leases.Acquire(ctx, tn.ID, "INT-7", "review", "alice", ttl); err != nil || again.Phase != "review" {
		t.Errorf("re-acquire by holder: %+v, %v", again, err)
	}
	renewed, err := leases.Renew(ctx, tn.ID, "INT-7", "alice", ttl)
	if err != nil {
		t.Fatal(err)
	}
	if !renewed.ExpiresAt.After(l.ExpiresAt) {
		t.Errorf("renewal did not extend: %v then %v", l.ExpiresAt, renewed.ExpiresAt)
	}
	if _, err := leases.Renew(ctx, tn.ID, "INT-7", "bob", ttl); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("renewing someone else's lease: err = %v, want ErrLeaseLost", err)
	}

	time.Sleep(ttl + 100*time.Millisecond)
	if _, err := leases.Renew(ctx, tn.ID, "INT-7", "alice", ttl); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("renewing an expired lease: err = %v, want ErrLeaseLost", err)
	}
	taken, err := leases.Acquire(ctx, tn.ID, "INT-7", "build", "bob", ttl)
	if err != nil {
		t.Fatalf("acquiring an expired lease: %v", err)
	}
	if taken.Holder != "bob" {
		t.Errorf("taken %+v", taken)
	}
	if err := leases.Release(ctx, tn.ID, "INT-7", "alice"); !errors.Is(err, ErrLeaseLost) {
		t.Errorf("release by the old holder: err = %v, want ErrLeaseLost", err)
	}
	if err := leases.Release(ctx, tn.ID, "INT-7", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := leases.Acquire(ctx, tn.ID, "INT-7", "build", "carol", ttl); err != nil {
		t.Errorf("acquire after release: %v", err)
	}
	if _, err := leases.Acquire(ctx, tn.ID, "INT-8", "build", "carol", 0); err == nil {
		t.Error("a zero ttl was accepted")
	}
}

func TestSubjectKeysInsertAndUpdate(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "keys-insert")
	keys := testDB.SubjectKeys()
	id := newSubject(t, tn)

	_, err := keys.Update(ctx, testKey(tn, id, "1", "nothing-yet"))
	wantErr(t, err, ErrNotFound, "update before any key")
	// First-use creation racing across processes: exactly one insert wins.
	var wg sync.WaitGroup
	results := make([]error, 4)
	for i := range results {
		wg.Go(func() {
			_, results[i] = keys.Insert(ctx, testKey(tn, id, "1", fmt.Sprintf("dek-%d", i)))
		})
	}
	wg.Wait()
	wins := 0
	for _, err := range results {
		switch {
		case err == nil:
			wins++
		case !errors.Is(err, ErrAlreadyExists):
			t.Errorf("losing insert: err = %v, want ErrAlreadyExists", err)
		}
	}
	if wins != 1 {
		t.Errorf("%d inserts won, want 1", wins)
	}

	updated, err := keys.Update(ctx, testKey(tn, id, "2", "rewrapped"))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Generation != 2 || updated.RewrappedAt == nil {
		t.Errorf("after update %+v", updated)
	}
	stale := updated
	stale.Generation = 1
	_, err = keys.Update(ctx, stale)
	wantErr(t, err, ErrConflict, "update at a stale generation")

	if err := testDB.Subjects().MarkShredded(ctx, tn.ID, id); err != nil {
		t.Fatal(err)
	}
	_, err = keys.Update(ctx, testKey(tn, id, "2", "resurrected"))
	wantErr(t, err, ErrNotFound, "update after shred")
	_, err = keys.Insert(ctx, testKey(tn, id, "2", "resurrected"))
	wantErr(t, err, ErrShredded, "insert after shred")
	shredded, err := testDB.Subjects().Shredded(ctx, tn.ID, id)
	if err != nil || !shredded {
		t.Errorf("Shredded = %v, %v; want true", shredded, err)
	}
	_, err = testDB.Subjects().Shredded(ctx, tn.ID, NewSubjectID())
	wantErr(t, err, ErrNotFound, "Shredded on a missing subject")
}

func TestSubjectKeysListForRotate(t *testing.T) {
	needDB(t)
	ctx := context.Background()
	tn := newTenant(t, "keys-rotate")
	keys := testDB.SubjectKeys()
	old, fresh := newSubject(t, tn), newSubject(t, tn)
	if _, err := keys.Put(ctx, testKey(tn, old, "1", "old")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cutoff := time.Now()
	time.Sleep(20 * time.Millisecond)
	if _, err := keys.Put(ctx, testKey(tn, fresh, "1", "fresh")); err != nil {
		t.Fatal(err)
	}

	due, err := keys.ListForRotate(ctx, tn.ID, cutoff, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0].SubjectID != old {
		t.Fatalf("due before rotation %+v", due)
	}
	rotated := due[0]
	rotated.Keyset = []byte("old+new")
	if _, err := keys.Put(ctx, rotated); err != nil {
		t.Fatal(err)
	}
	if due, err := keys.ListForRotate(ctx, tn.ID, cutoff, 10); err != nil || len(due) != 0 {
		t.Errorf("due after rotation %+v, %v", due, err)
	}
}
