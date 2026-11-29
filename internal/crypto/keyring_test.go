// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tink-crypto/tink-go/v2/keyset"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fixture is a set of tenants, each with its own fakekms KEK, over one
// in-memory key store.
type fixture struct {
	t       *testing.T
	store   *MemoryKeyStore
	tenants TenantKEKMap
	clock   *fakeClock
}

func newFixture(t *testing.T, tenants ...string) *fixture {
	t.Helper()
	f := &fixture{t: t, store: NewMemoryKeyStore(), tenants: TenantKEKMap{}, clock: newClock()}
	for _, id := range tenants {
		f.tenants[id] = f.newKEK()
	}
	return f
}

func (f *fixture) newKEK() string {
	f.t.Helper()
	uri, err := NewFakeKEKURI()
	if err != nil {
		f.t.Fatal(err)
	}
	return uri
}

// config is the fixture's keyring configuration, before mod.
func (f *fixture) config(mod ...func(*Config)) Config {
	cfg := Config{KEKs: FakeKMS{}, Keys: f.store, Tenants: f.tenants, Now: f.clock.Now}
	for _, m := range mod {
		m(&cfg)
	}
	return cfg
}

// keyring is a keyring (a replica, with its own cache) over the fixture.
func (f *fixture) keyring(mod ...func(*Config)) *Keyring {
	f.t.Helper()
	k, err := NewKeyring(f.config(mod...))
	if err != nil {
		f.t.Fatal(err)
	}
	return k
}

func (f *fixture) wrapped(tenantID, subjectID string) WrappedKey {
	f.t.Helper()
	wk, err := f.store.Get(context.Background(), tenantID, subjectID)
	if err != nil {
		f.t.Fatalf("Get(%s, %s) = %v", tenantID, subjectID, err)
	}
	return wk
}

func emailAAD(tenantID, subjectID string) AAD {
	return AAD{TenantID: tenantID, SubjectID: subjectID, Table: "people", Column: "email", PK: subjectID}
}

func mustEncrypt(t *testing.T, k *Keyring, aad AAD, plaintext string) []byte {
	t.Helper()
	ct, err := k.Encrypt(context.Background(), aad, []byte(plaintext))
	if err != nil {
		t.Fatalf("Encrypt(%s) = %v", aad, err)
	}
	return ct
}

func assertDecrypts(t *testing.T, k *Keyring, aad AAD, ct []byte, want string) {
	t.Helper()
	pt, err := k.Decrypt(context.Background(), aad, ct)
	if err != nil {
		t.Fatalf("Decrypt(%s) = %v", aad, err)
	}
	if string(pt) != want {
		t.Fatalf("Decrypt(%s) = %q, want %q", aad, pt, want)
	}
}

func TestNewKeyringValidates(t *testing.T) {
	f := newFixture(t, "t1")
	for name, mod := range map[string]func(*Config){
		"no KEKs":        func(c *Config) { c.KEKs = nil },
		"no store":       func(c *Config) { c.Keys = nil },
		"no tenants":     func(c *Config) { c.Tenants = nil },
		"negative TTL":   func(c *Config) { c.CacheTTL = -time.Second },
		"negative size":  func(c *Config) { c.CacheSize = -1 },
		"negative batch": func(c *Config) { c.BatchSize = -1 },
	} {
		if _, err := NewKeyring(f.config(mod)); err == nil {
			t.Errorf("%s: NewKeyring succeeded", name)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	k := f.keyring()

	cells := map[AAD]string{
		emailAAD("t1", "alice"): "alice@example.com",
		{TenantID: "t1", SubjectID: "alice", Table: "people", Column: "skills", PK: "alice"}: "go, tink",
		emailAAD("t1", "bob"): "bob@example.com",
		{TenantID: "t1", SubjectID: "t1", Table: "tenant_secrets", Column: "value", PK: "webhook"}: "s3cr3t",
		emailAAD("t1", "empty"): "",
	}
	cts := map[AAD][]byte{}
	for aad, pt := range cells {
		ct := mustEncrypt(t, k, aad, pt)
		if pt != "" && bytes.Contains(ct, []byte(pt)) {
			t.Errorf("ciphertext for %s contains the plaintext", aad)
		}
		cts[aad] = ct
	}
	if got := f.store.Len(); got != 4 {
		t.Errorf("store holds %d keys, want one per subject (4)", got)
	}
	// The writing replica, and a cold one that must unwrap from the store.
	for _, r := range []*Keyring{k, f.keyring()} {
		for aad, pt := range cells {
			assertDecrypts(t, r, aad, cts[aad], pt)
		}
	}

	a1, err := k.AEAD(ctx, "t1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	ct, err := a1.Encrypt([]byte("x"), []byte("ad"))
	if err != nil {
		t.Fatal(err)
	}
	a2, err := f.keyring().AEAD(ctx, "t1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if pt, err := a2.Decrypt(ct, []byte("ad")); err != nil || string(pt) != "x" {
		t.Errorf("AEAD round trip = %q, %v", pt, err)
	}

	wk := f.wrapped("t1", "alice")
	if wk.KEKURI != f.tenants["t1"] || wk.KEKVersion == "" || !wk.CreatedAt.Equal(f.clock.Now()) {
		t.Errorf("wrapped key metadata = %+v", wk)
	}
}

func TestAADSwapFailsDecryption(t *testing.T) {
	f := newFixture(t, "t1", "t2")
	k := f.keyring()
	aad := AAD{TenantID: "t1", SubjectID: "alice", Table: "people", Column: "email", PK: "1"}
	ct := mustEncrypt(t, k, aad, "alice@example.com")
	// Give the swapped-to subject and tenant DEKs of their own, so the
	// failure is the ciphertext's, not a missing key.
	mustEncrypt(t, k, AAD{TenantID: "t1", SubjectID: "bob", Table: "people", Column: "email", PK: "1"}, "b")
	mustEncrypt(t, k, AAD{TenantID: "t2", SubjectID: "alice", Table: "people", Column: "email", PK: "1"}, "a")

	for name, swap := range map[string]func(*AAD){
		"tenant":  func(a *AAD) { a.TenantID = "t2" },
		"subject": func(a *AAD) { a.SubjectID = "bob" },
		"table":   func(a *AAD) { a.Table = "profiles" },
		"column":  func(a *AAD) { a.Column = "name" },
		"pk":      func(a *AAD) { a.PK = "2" },
	} {
		swapped := aad
		swap(&swapped)
		for _, r := range []*Keyring{k, f.keyring()} {
			if _, err := r.Decrypt(context.Background(), swapped, ct); !errors.Is(err, ErrDecrypt) {
				t.Errorf("%s swapped: Decrypt = %v, want ErrDecrypt", name, err)
			}
		}
	}

	tampered := bytes.Clone(ct)
	tampered[len(tampered)-1] ^= 1
	if _, err := k.Decrypt(context.Background(), aad, tampered); !errors.Is(err, ErrDecrypt) {
		t.Errorf("tampered: Decrypt = %v, want ErrDecrypt", err)
	}
	assertDecrypts(t, k, aad, ct, "alice@example.com")
}

// shredSet is a ShredChecker over a set of subject ids.
type shredSet struct {
	mu  sync.Mutex
	ids map[string]bool
}

func (s *shredSet) mark(subjectID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ids == nil {
		s.ids = map[string]bool{}
	}
	s.ids[subjectID] = true
}

func (s *shredSet) Shredded(_ context.Context, _, subjectID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ids[subjectID], nil
}

func TestShred(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	k := f.keyring()
	aad := emailAAD("t1", "alice")
	ct := mustEncrypt(t, k, aad, "alice@example.com")
	other := mustEncrypt(t, k, emailAAD("t1", "bob"), "bob@example.com")

	if err := k.Shred(ctx, "t1", "alice"); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*Keyring{k, f.keyring()} {
		if _, err := r.Decrypt(ctx, aad, ct); !errors.Is(err, ErrKeyNotFound) {
			t.Errorf("Decrypt after Shred = %v, want ErrKeyNotFound", err)
		}
	}
	// A decrypt never creates a key: the subject stays shredded.
	if _, err := f.store.Get(ctx, "t1", "alice"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Decrypt recreated the shredded key: %v", err)
	}
	assertDecrypts(t, k, emailAAD("t1", "bob"), other, "bob@example.com")
	if err := k.Shred(ctx, "t1", "alice"); err != nil {
		t.Errorf("second Shred = %v, want nil", err)
	}

	// Without a ShredChecker a later write mints a fresh DEK, which still
	// cannot read what was written before the shred.
	mustEncrypt(t, k, aad, "new")
	if _, err := k.Decrypt(ctx, aad, ct); !errors.Is(err, ErrDecrypt) {
		t.Errorf("old ciphertext under the fresh DEK: Decrypt = %v, want ErrDecrypt", err)
	}
}

func TestShredWithShredChecker(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	shredded := &shredSet{}
	k := f.keyring(func(c *Config) { c.Shredded = shredded })
	aad := emailAAD("t1", "alice")
	ct := mustEncrypt(t, k, aad, "alice@example.com")

	shredded.mark("alice")
	if err := k.Shred(ctx, "t1", "alice"); err != nil {
		t.Fatal(err)
	}
	_, err := k.Decrypt(ctx, aad, ct)
	if !errors.Is(err, ErrShredded) || !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Decrypt after Shred = %v, want ErrShredded (and ErrKeyNotFound)", err)
	}
	if _, err := k.Encrypt(ctx, aad, []byte("again")); !errors.Is(err, ErrShredded) {
		t.Errorf("Encrypt after Shred = %v, want ErrShredded", err)
	}
	if _, err := k.AEAD(ctx, "t1", "alice"); !errors.Is(err, ErrShredded) {
		t.Errorf("AEAD after Shred = %v, want ErrShredded", err)
	}
	if f.store.Len() != 0 {
		t.Errorf("a key was created for a shredded subject")
	}
	// A never-written subject is plain not-found on read.
	if _, err := k.Decrypt(ctx, emailAAD("t1", "carol"), ct); !errors.Is(err, ErrKeyNotFound) ||
		errors.Is(err, ErrShredded) {
		t.Errorf("Decrypt for an unknown subject = %v, want ErrKeyNotFound only", err)
	}
}

func TestCacheTTL(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	k := f.keyring(func(c *Config) { c.CacheTTL = time.Minute })
	aad := emailAAD("t1", "alice")
	ct := mustEncrypt(t, k, aad, "alice@example.com")

	// Remove the key behind the keyring's back: only the cache can serve it.
	if err := f.store.Delete(ctx, "t1", "alice"); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(59 * time.Second)
	assertDecrypts(t, k, aad, ct, "alice@example.com")
	f.clock.Advance(time.Second)
	if _, err := k.Decrypt(ctx, aad, ct); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Decrypt after the TTL = %v, want ErrKeyNotFound", err)
	}
}

func TestCacheSizeAndEvict(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "t1")
	k := f.keyring(func(c *Config) { c.CacheSize = 2 })
	cts := map[string][]byte{}
	for _, s := range []string{"a", "b", "c"} {
		cts[s] = mustEncrypt(t, k, emailAAD("t1", s), s)
	}
	if n := k.cacheLen(); n != 2 {
		t.Fatalf("cache holds %d, want 2", n)
	}
	for _, s := range []string{"a", "b", "c"} {
		if err := f.store.Delete(ctx, "t1", s); err != nil {
			t.Fatal(err)
		}
	}
	// a was least recently used, so it went; b and c are still cached.
	if _, err := k.Decrypt(ctx, emailAAD("t1", "a"), cts["a"]); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Decrypt(a) = %v, want ErrKeyNotFound", err)
	}
	assertDecrypts(t, k, emailAAD("t1", "b"), cts["b"], "b")
	assertDecrypts(t, k, emailAAD("t1", "c"), cts["c"], "c")

	k.Evict("t1", "c")
	if _, err := k.Decrypt(ctx, emailAAD("t1", "c"), cts["c"]); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("Decrypt(c) after Evict = %v, want ErrKeyNotFound", err)
	}
}

// countingStore counts key creations, through Insert or Put.
type countingStore struct {
	*MemoryKeyStore
	creates atomic.Int32
}

func (s *countingStore) Insert(ctx context.Context, key WrappedKey) error {
	err := s.MemoryKeyStore.Insert(ctx, key)
	if err == nil {
		s.creates.Add(1)
	}
	return err
}

func (s *countingStore) Put(ctx context.Context, key WrappedKey) error {
	s.creates.Add(1)
	return s.MemoryKeyStore.Put(ctx, key)
}

// putOnlyStore hides every optional interface: the bare KeyStore.
type putOnlyStore struct{ KeyStore }

func TestConcurrentFirstUseCreatesOneDEK(t *testing.T) {
	for name, wrap := range map[string]func(*countingStore) KeyStore{
		"KeyInserter": func(s *countingStore) KeyStore { return s },
		"Put only":    func(s *countingStore) KeyStore { return putOnlyStore{s} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "t1")
			store := &countingStore{MemoryKeyStore: f.store}
			k := f.keyring(func(c *Config) { c.Keys = wrap(store) })
			aad := emailAAD("t1", "alice")

			const n = 32
			cts := make([][]byte, n)
			var wg sync.WaitGroup
			start := make(chan struct{})
			for i := range n {
				wg.Go(func() {
					<-start
					ct, err := k.Encrypt(context.Background(), aad, []byte("v"))
					if err != nil {
						t.Error(err)
					}
					cts[i] = ct
				})
			}
			close(start)
			wg.Wait()
			if got := store.creates.Load(); got != 1 {
				t.Errorf("%d DEKs created, want 1", got)
			}
			cold := f.keyring()
			for _, ct := range cts {
				assertDecrypts(t, cold, aad, ct, "v")
			}
		})
	}
}

func TestConcurrentFirstUseAcrossReplicas(t *testing.T) {
	// Two processes share only the store; Insert's create-only semantics
	// make the loser adopt the winner's DEK.
	f := newFixture(t, "t1")
	replicas := []*Keyring{f.keyring(), f.keyring()}
	aad := emailAAD("t1", "alice")
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		cts   [][]byte
		start = make(chan struct{})
	)
	for i := range 16 {
		wg.Go(func() {
			<-start
			ct, err := replicas[i%2].Encrypt(context.Background(), aad, []byte("v"))
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			cts = append(cts, ct)
			mu.Unlock()
		})
	}
	close(start)
	wg.Wait()
	cold := f.keyring()
	for _, ct := range cts {
		assertDecrypts(t, cold, aad, ct, "v")
	}
}

func TestWrongTenantKEKCannotUnwrap(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "a", "b")
	k := f.keyring()
	aad := emailAAD("a", "alice")
	ct := mustEncrypt(t, k, aad, "alice@example.com")
	wk := f.wrapped("a", "alice")

	read := func(kekURI string, ad []byte) error {
		kek, err := FakeKMS{}.KEK(ctx, kekURI)
		if err != nil {
			t.Fatal(err)
		}
		_, err = keyset.ReadWithAssociatedData(keyset.NewBinaryReader(bytes.NewReader(wk.Keyset)), kek, ad)
		return err
	}
	if err := read(f.tenants["a"], wrapAD("a", "alice")); err != nil {
		t.Fatalf("tenant a's KEK cannot unwrap its own DEK: %v", err)
	}
	if err := read(f.tenants["b"], wrapAD("a", "alice")); err == nil {
		t.Error("tenant b's KEK unwrapped tenant a's DEK")
	}
	if err := read(f.tenants["a"], wrapAD("b", "alice")); err == nil {
		t.Error("tenant a's DEK unwrapped under tenant b's associated data")
	}

	// The row pointed at tenant b's KEK: unwrapping fails, and no new DEK is
	// created over it.
	forged := wk
	forged.KEKURI = f.tenants["b"]
	if err := f.store.Put(ctx, forged); err != nil {
		t.Fatal(err)
	}
	if _, err := f.keyring().Decrypt(ctx, aad, ct); err == nil {
		t.Error("Decrypt succeeded with the DEK re-pointed at tenant b's KEK")
	}

	// The row copied into tenant b: its associated data no longer matches.
	copied := wk
	copied.TenantID = "b"
	if err := f.store.Put(ctx, copied); err != nil {
		t.Fatal(err)
	}
	if _, err := f.keyring().Decrypt(ctx, emailAAD("b", "alice"), ct); err == nil {
		t.Error("tenant a's DEK, copied into tenant b, decrypted")
	}
}

// getCounter counts store reads.
type getCounter struct {
	*MemoryKeyStore
	gets atomic.Int32
}

func (s *getCounter) Get(ctx context.Context, tenantID, subjectID string) (WrappedKey, error) {
	s.gets.Add(1)
	return s.MemoryKeyStore.Get(ctx, tenantID, subjectID)
}

func TestBadCiphertextDoesNotReload(t *testing.T) {
	f := newFixture(t, "t1")
	store := &getCounter{MemoryKeyStore: f.store}
	k := f.keyring(func(c *Config) { c.Keys = store })
	aad := emailAAD("t1", "alice")
	ct := mustEncrypt(t, k, aad, "alice@example.com")
	reads := store.gets.Load()

	tampered := bytes.Clone(ct)
	tampered[len(tampered)-1] ^= 1
	for range 3 {
		if _, err := k.Decrypt(context.Background(), aad, tampered); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("Decrypt(tampered) = %v, want ErrDecrypt", err)
		}
	}
	if got := store.gets.Load() - reads; got != 0 {
		t.Errorf("a bad ciphertext for a known key made %d store reads, want 0", got)
	}
}
