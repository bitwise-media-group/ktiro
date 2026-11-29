// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tink-crypto/tink-go/v2/aead"
	"github.com/tink-crypto/tink-go/v2/keyset"
	"github.com/tink-crypto/tink-go/v2/tink"
)

// Defaults for the zero values of Config.
const (
	DefaultCacheTTL      = 5 * time.Minute
	DefaultCacheSize     = 4096
	DefaultBatchSize     = 100
	DefaultKEKGeneration = "1"
)

var (
	// ErrShredded reports a subject that has been crypto-shredded. It also
	// matches ErrKeyNotFound, since a shredded subject has no key.
	ErrShredded error = &sentinel{msg: "crypto: subject shredded", parent: ErrKeyNotFound}

	// ErrDecrypt reports a ciphertext that does not decrypt under the
	// subject's DEK with the given AAD: tampered, truncated, or moved from
	// another tenant, subject, table, column or row.
	ErrDecrypt = errors.New("crypto: decryption failed")
)

// sentinel is an error value that also matches its parent with errors.Is.
type sentinel struct {
	msg    string
	parent error
}

func (e *sentinel) Error() string { return e.msg }
func (e *sentinel) Unwrap() error { return e.parent }

// Config wires a Keyring.
type Config struct {
	// KEKs opens tenant KEKs: a KEKProviders router in production, FakeKMS
	// in tests. Required.
	KEKs KEKProvider
	// Keys persists wrapped DEKs. Required. If it is also a KeyInserter,
	// KeyUpdater or RotationLister, the keyring uses that.
	Keys KeyStore
	// Tenants resolves each tenant's current KEK URI. Required.
	Tenants TenantKEKs
	// Shredded, when set, stops a DEK being created for a shredded subject
	// and makes reads of one fail with ErrShredded. Without it a write for a
	// shredded subject id creates a fresh DEK (older ciphertexts stay
	// unreadable), and reads fail with ErrKeyNotFound.
	Shredded ShredChecker
	// CacheTTL is how long an unwrapped DEK is cached; zero means
	// DefaultCacheTTL. It bounds how long another replica keeps serving a
	// subject this replica shredded, or keeps an unrotated keyset.
	CacheTTL time.Duration
	// CacheSize caps the cached DEKs, least recently used out first; zero
	// means DefaultCacheSize.
	CacheSize int
	// KEKGeneration versions KEKs whose provider does not implement
	// KEKVersioner (AWS KMS, fakekms). Change it to make the rewrap job
	// re-wrap every such DEK; zero means DefaultKEKGeneration.
	KEKGeneration string
	// BatchSize is how many keys the rewrap and rotate jobs list per batch;
	// zero means DefaultBatchSize.
	BatchSize int
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Keyring gives each (tenant, subject) an AEAD: the subject's DEK, made on
// first write, stored wrapped by the tenant's KEK and cached unwrapped for
// CacheTTL. It is safe for concurrent use; all loads, creations, shreds and
// job updates of one subject are serialised within the process.
type Keyring struct {
	cfg Config

	mu       sync.Mutex
	entries  map[subject]*list.Element
	lru      *list.List
	locks    map[subject]*subjectLock
	versions map[string]cachedVersion
}

type subject struct{ tenant, id string }

type cacheEntry struct {
	subject
	dek     *dek
	expires time.Time
}

// dek is an unwrapped DEK: its AEAD, and the ids of the keys in its keyset.
type dek struct {
	aead   tink.AEAD
	keyIDs map[uint32]bool
}

// tinkPrefix is the first byte of a ciphertext from a TINK-prefixed key,
// followed by the 4-byte big-endian key id.
const tinkPrefix = 0x01

// knows reports whether ct names a key this keyset holds; a ciphertext with
// no TINK prefix is not this keyset's to judge, so it counts as known.
func (d *dek) knows(ct []byte) bool {
	if len(ct) < 5 || ct[0] != tinkPrefix {
		return true
	}
	return d.keyIDs[binary.BigEndian.Uint32(ct[1:5])]
}

func newDEK(h *keyset.Handle) (*dek, error) {
	a, err := aead.New(h)
	if err != nil {
		return nil, err
	}
	d := &dek{aead: a, keyIDs: map[uint32]bool{}}
	for _, info := range h.KeysetInfo().GetKeyInfo() {
		d.keyIDs[info.GetKeyId()] = true
	}
	return d, nil
}

type cachedVersion struct {
	version string
	expires time.Time
}

type subjectLock struct {
	mu   sync.Mutex
	refs int
}

// NewKeyring validates cfg, fills its defaults and returns a Keyring.
func NewKeyring(cfg Config) (*Keyring, error) {
	switch {
	case cfg.KEKs == nil:
		return nil, errors.New("crypto: keyring needs a KEK provider")
	case cfg.Keys == nil:
		return nil, errors.New("crypto: keyring needs a key store")
	case cfg.Tenants == nil:
		return nil, errors.New("crypto: keyring needs tenant KEKs")
	case cfg.CacheTTL < 0, cfg.CacheSize < 0, cfg.BatchSize < 0:
		return nil, errors.New("crypto: keyring cache TTL, cache size and batch size must not be negative")
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = DefaultCacheTTL
	}
	if cfg.CacheSize == 0 {
		cfg.CacheSize = DefaultCacheSize
	}
	if cfg.BatchSize == 0 {
		cfg.BatchSize = DefaultBatchSize
	}
	if cfg.KEKGeneration == "" {
		cfg.KEKGeneration = DefaultKEKGeneration
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Keyring{
		cfg:      cfg,
		entries:  map[subject]*list.Element{},
		lru:      list.New(),
		locks:    map[subject]*subjectLock{},
		versions: map[string]cachedVersion{},
	}, nil
}

// AEAD returns the subject's DEK as an AEAD, creating the DEK if the subject
// has none. Callers encrypting columns should use Encrypt and Decrypt, which
// apply the canonical AAD; AEAD is for values that are not column cells.
func (k *Keyring) AEAD(ctx context.Context, tenantID, subjectID string) (tink.AEAD, error) {
	if tenantID == "" || subjectID == "" {
		return nil, errors.New("crypto: tenant and subject ids are required")
	}
	d, _, err := k.dek(ctx, subject{tenantID, subjectID}, true)
	if err != nil {
		return nil, err
	}
	return d.aead, nil
}

// Encrypt encrypts plaintext under aad's subject's DEK, bound to aad. It
// creates the DEK on the subject's first write; for a shredded subject it
// fails with ErrShredded when Config.Shredded is set.
func (k *Keyring) Encrypt(ctx context.Context, aad AAD, plaintext []byte) ([]byte, error) {
	if err := aad.Validate(); err != nil {
		return nil, err
	}
	d, _, err := k.dek(ctx, subject{aad.TenantID, aad.SubjectID}, true)
	if err != nil {
		return nil, err
	}
	ct, err := d.aead.Encrypt(plaintext, aad.Bytes())
	if err != nil {
		return nil, fmt.Errorf("crypto: encrypt: %w", err)
	}
	return ct, nil
}

// Decrypt decrypts ciphertext written by Encrypt with the same aad. It never
// creates a DEK: a subject with none fails with ErrKeyNotFound, or
// ErrShredded, and a ciphertext that does not match fails with ErrDecrypt.
func (k *Keyring) Decrypt(ctx context.Context, aad AAD, ciphertext []byte) ([]byte, error) {
	if err := aad.Validate(); err != nil {
		return nil, err
	}
	s := subject{aad.TenantID, aad.SubjectID}
	ad := aad.Bytes()
	d, cached, err := k.dek(ctx, s, false)
	if err != nil {
		return nil, err
	}
	if cached && !d.knows(ciphertext) {
		// The cached keyset predates a rotation another replica wrote:
		// reload it from the store. Only an unknown key id triggers this,
		// so a merely bad ciphertext costs no KMS call.
		k.Evict(s.tenant, s.id)
		if d, _, err = k.dek(ctx, s, false); err != nil {
			return nil, err
		}
	}
	pt, err := d.aead.Decrypt(ciphertext, ad)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	return pt, nil
}

// Evict drops the subject's unwrapped DEK from the cache.
func (k *Keyring) Evict(tenantID, subjectID string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if el, ok := k.entries[subject{tenantID, subjectID}]; ok {
		k.removeLocked(el)
	}
}

// Shred crypto-shreds the subject: it deletes the wrapped DEK and evicts the
// cached one, so nothing encrypted for the subject can be decrypted again,
// wherever copies of it survive. It cannot be undone, and shredding a
// subject with no key succeeds. Other replicas forget the DEK within their
// CacheTTL. Mark the subject shredded for the ShredChecker before calling
// Shred, so no write recreates a DEK in between.
func (k *Keyring) Shred(ctx context.Context, tenantID, subjectID string) error {
	s := subject{tenantID, subjectID}
	unlock := k.lock(s)
	defer unlock()
	if err := k.cfg.Keys.Delete(ctx, tenantID, subjectID); err != nil && !errors.Is(err, ErrKeyNotFound) {
		return fmt.Errorf("crypto: shred tenant %q subject %q: %w", tenantID, subjectID, err)
	}
	k.Evict(tenantID, subjectID)
	return nil
}

// dek returns the subject's DEK, from the cache or the store, creating it
// when create is set. cached reports a cache hit.
func (k *Keyring) dek(ctx context.Context, s subject, create bool) (d *dek, cached bool, err error) {
	if d := k.cached(s); d != nil {
		return d, true, nil
	}
	unlock := k.lock(s)
	defer unlock()
	if d := k.cached(s); d != nil {
		return d, true, nil
	}
	var h *keyset.Handle
	wk, err := k.cfg.Keys.Get(ctx, s.tenant, s.id)
	switch {
	case err == nil:
		h, err = k.unwrap(ctx, wk)
	case errors.Is(err, ErrKeyNotFound):
		if err = k.checkShredded(ctx, s); err != nil {
			break
		}
		if !create {
			err = fmt.Errorf("%w: tenant %q subject %q", ErrKeyNotFound, s.tenant, s.id)
			break
		}
		h, err = k.create(ctx, s)
	default:
		err = fmt.Errorf("crypto: load key for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	if err != nil {
		return nil, false, err
	}
	if d, err = newDEK(h); err != nil {
		return nil, false, fmt.Errorf("crypto: DEK for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	k.put(s, d)
	return d, false, nil
}

func (k *Keyring) checkShredded(ctx context.Context, s subject) error {
	if k.cfg.Shredded == nil {
		return nil
	}
	shredded, err := k.cfg.Shredded.Shredded(ctx, s.tenant, s.id)
	if err != nil {
		return fmt.Errorf("crypto: shred check for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	if shredded {
		return fmt.Errorf("%w: tenant %q subject %q", ErrShredded, s.tenant, s.id)
	}
	return nil
}

// create makes, wraps and stores a new DEK for s; its caller holds s's lock.
func (k *Keyring) create(ctx context.Context, s subject) (*keyset.Handle, error) {
	uri, version, err := k.current(ctx, s.tenant, false)
	if err != nil {
		return nil, err
	}
	h, err := keyset.NewHandle(aead.AES256GCMKeyTemplate())
	if err != nil {
		return nil, fmt.Errorf("crypto: new DEK: %w", err)
	}
	blob, err := k.wrap(ctx, h, uri, s)
	if err != nil {
		return nil, err
	}
	wk := WrappedKey{
		TenantID: s.tenant, SubjectID: s.id, KEKURI: uri, KEKVersion: version,
		Keyset: blob, CreatedAt: k.cfg.Now(),
	}
	ins, ok := k.cfg.Keys.(KeyInserter)
	if !ok {
		if err := k.cfg.Keys.Put(ctx, wk); err != nil {
			return nil, fmt.Errorf("crypto: store key for tenant %q subject %q: %w", s.tenant, s.id, err)
		}
		return h, nil
	}
	err = ins.Insert(ctx, wk)
	switch {
	case err == nil:
		return h, nil
	case errors.Is(err, ErrKeyExists):
		// Another process created it first: use theirs.
		existing, err := k.cfg.Keys.Get(ctx, s.tenant, s.id)
		if err != nil {
			return nil, fmt.Errorf("crypto: load key for tenant %q subject %q: %w", s.tenant, s.id, err)
		}
		return k.unwrap(ctx, existing)
	default:
		return nil, fmt.Errorf("crypto: store key for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
}

// update writes back a key the jobs changed: through KeyUpdater when the
// store has it, so a key shredded meanwhile by another process stays
// shredded, and through Put otherwise.
func (k *Keyring) update(ctx context.Context, wk WrappedKey) error {
	if u, ok := k.cfg.Keys.(KeyUpdater); ok {
		return u.Update(ctx, wk)
	}
	return k.cfg.Keys.Put(ctx, wk)
}

func (k *Keyring) unwrap(ctx context.Context, wk WrappedKey) (*keyset.Handle, error) {
	kek, err := k.cfg.KEKs.KEK(ctx, wk.KEKURI)
	if err != nil {
		return nil, err
	}
	h, err := keyset.ReadWithAssociatedData(keyset.NewBinaryReader(bytes.NewReader(wk.Keyset)), kek,
		wrapAD(wk.TenantID, wk.SubjectID))
	if err != nil {
		return nil, fmt.Errorf("crypto: unwrap DEK for tenant %q subject %q: %w", wk.TenantID, wk.SubjectID, err)
	}
	return h, nil
}

func (k *Keyring) wrap(ctx context.Context, h *keyset.Handle, kekURI string, s subject) ([]byte, error) {
	kek, err := k.cfg.KEKs.KEK(ctx, kekURI)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := h.WriteWithAssociatedData(keyset.NewBinaryWriter(&buf), kek, wrapAD(s.tenant, s.id)); err != nil {
		return nil, fmt.Errorf("crypto: wrap DEK for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	return buf.Bytes(), nil
}

// current returns the tenant's KEK URI and its current version token; fresh
// bypasses the version cache.
func (k *Keyring) current(ctx context.Context, tenantID string, fresh bool) (uri, version string, err error) {
	uri, err = k.cfg.Tenants.KEKURI(ctx, tenantID)
	if err != nil {
		return "", "", err
	}
	version, err = k.kekVersion(ctx, uri, fresh)
	return uri, version, err
}

// kekVersion is the KEK's version token: the provider's KEKVersion when it
// has one, or else the generation token, "gen/<KEKGeneration>/<the first 16
// hex digits of sha256(uri)>". Both change when the tenant's KEK URI does.
func (k *Keyring) kekVersion(ctx context.Context, uri string, fresh bool) (string, error) {
	if v, ok := k.cfg.KEKs.(KEKVersioner); ok {
		now := k.cfg.Now()
		if !fresh {
			k.mu.Lock()
			c, hit := k.versions[uri]
			k.mu.Unlock()
			if hit && now.Before(c.expires) {
				return c.version, nil
			}
		}
		version, err := v.KEKVersion(ctx, uri)
		switch {
		case err == nil:
			k.mu.Lock()
			k.versions[uri] = cachedVersion{version: version, expires: now.Add(k.cfg.CacheTTL)}
			k.mu.Unlock()
			return version, nil
		case !errors.Is(err, errors.ErrUnsupported):
			return "", fmt.Errorf("crypto: KEK version: %w", err)
		}
	}
	sum := sha256.Sum256([]byte(uri))
	return "gen/" + k.cfg.KEKGeneration + "/" + hex.EncodeToString(sum[:8]), nil
}

// lock serialises work on one subject and returns its unlock.
func (k *Keyring) lock(s subject) func() {
	k.mu.Lock()
	l, ok := k.locks[s]
	if !ok {
		l = &subjectLock{}
		k.locks[s] = l
	}
	l.refs++
	k.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		k.mu.Lock()
		if l.refs--; l.refs == 0 {
			delete(k.locks, s)
		}
		k.mu.Unlock()
	}
}

func (k *Keyring) cached(s subject) *dek {
	k.mu.Lock()
	defer k.mu.Unlock()
	el, ok := k.entries[s]
	if !ok {
		return nil
	}
	e := el.Value.(*cacheEntry)
	if !k.cfg.Now().Before(e.expires) {
		k.removeLocked(el)
		return nil
	}
	k.lru.MoveToFront(el)
	return e.dek
}

func (k *Keyring) put(s subject, d *dek) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e := &cacheEntry{subject: s, dek: d, expires: k.cfg.Now().Add(k.cfg.CacheTTL)}
	if el, ok := k.entries[s]; ok {
		el.Value = e
		k.lru.MoveToFront(el)
		return
	}
	k.entries[s] = k.lru.PushFront(e)
	for k.lru.Len() > k.cfg.CacheSize {
		k.removeLocked(k.lru.Back())
	}
}

func (k *Keyring) removeLocked(el *list.Element) {
	k.lru.Remove(el)
	delete(k.entries, el.Value.(*cacheEntry).subject)
}

// cacheLen is the number of cached DEKs, for tests.
func (k *Keyring) cacheLen() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.lru.Len()
}
