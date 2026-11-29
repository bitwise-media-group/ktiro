// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package crypto

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tink-crypto/tink-go/v2/aead"
	"github.com/tink-crypto/tink-go/v2/keyset"
)

// ErrRotateUnsupported reports a key store that is not a RotationLister.
var ErrRotateUnsupported = errors.New("crypto: the key store cannot list keys for rotation")

// Rewrap re-wraps every DEK of the tenant whose recorded KEK version is not
// the current one, under the tenant's current KEK URI and version. The DEK
// itself, and so every ciphertext, is unchanged. It reads the current
// version afresh, bypassing the version cache.
//
// It is idempotent and resumable: a re-wrapped key no longer matches the
// listing, so a run picks up where an interrupted one stopped, and a second
// run finds nothing to do. It works in batches of Config.BatchSize until the
// listing is exhausted; a key that fails is left for the next run, and the
// failures are returned joined, after the rest of the run. It returns how many keys it
// re-wrapped. Run it from one process at a time (a leader-elected
// controller), like Rotate.
func (k *Keyring) Rewrap(ctx context.Context, tenantID string) (int, error) {
	uri, version, err := k.current(ctx, tenantID, true)
	if err != nil {
		return 0, err
	}
	return k.batches(ctx,
		func(limit int) ([]WrappedKey, error) {
			return k.cfg.Keys.ListForRewrap(ctx, tenantID, version, limit)
		},
		func(listed WrappedKey) (bool, error) {
			return k.rewrapOne(ctx, listed, uri, version)
		})
}

func (k *Keyring) rewrapOne(ctx context.Context, listed WrappedKey, uri, version string) (bool, error) {
	return k.rewriteKey(ctx, listed, uri, version,
		func(wk WrappedKey) bool { return wk.KEKVersion != version || wk.KEKURI != uri },
		func(h *keyset.Handle) (*keyset.Handle, error) { return h, nil })
}

// Rotate gives every DEK of the tenant whose primary is older than olderThan
// a new AES-256-GCM primary key. The older keys stay in the keyset, so
// existing ciphertexts still decrypt, and new ones use the new primary. Each
// rotated keyset is stored wrapped under the tenant's current KEK, so a
// rotation also re-wraps. Old keys are never removed: dropping one would
// need its ciphertexts re-encrypted first.
//
// It is idempotent, batched and resumable as Rewrap is: a rotated key's
// RotatedAt is now, so it drops out of the listing. The store must be a
// RotationLister, or it fails with ErrRotateUnsupported. It returns how many
// keys it rotated.
func (k *Keyring) Rotate(ctx context.Context, tenantID string, olderThan time.Duration) (int, error) {
	if olderThan < 0 {
		return 0, errors.New("crypto: rotate: olderThan must not be negative")
	}
	rl, ok := k.cfg.Keys.(RotationLister)
	if !ok {
		return 0, ErrRotateUnsupported
	}
	uri, version, err := k.current(ctx, tenantID, true)
	if err != nil {
		return 0, err
	}
	cutoff := k.cfg.Now().Add(-olderThan)
	return k.batches(ctx,
		func(limit int) ([]WrappedKey, error) {
			return rl.ListForRotate(ctx, tenantID, cutoff, limit)
		},
		func(listed WrappedKey) (bool, error) {
			return k.rotateOne(ctx, listed, uri, version, cutoff)
		})
}

func (k *Keyring) rotateOne(
	ctx context.Context, listed WrappedKey, uri, version string, cutoff time.Time,
) (bool, error) {
	return k.rewriteKey(ctx, listed, uri, version,
		func(wk WrappedKey) bool { return wk.LastRotated().Before(cutoff) },
		func(h *keyset.Handle) (*keyset.Handle, error) {
			m := keyset.NewManagerFromHandle(h)
			id, err := m.Add(aead.AES256GCMKeyTemplate())
			if err != nil {
				return nil, err
			}
			if err := m.SetPrimary(id); err != nil {
				return nil, err
			}
			return m.Handle()
		})
}

// rewriteKey re-reads listed under its subject's lock and, if it still
// needs it, unwraps it, applies change, wraps it under uri and writes it
// back. It reports whether it wrote; a key shredded meanwhile is skipped.
func (k *Keyring) rewriteKey(
	ctx context.Context, listed WrappedKey, uri, version string,
	needs func(WrappedKey) bool, change func(*keyset.Handle) (*keyset.Handle, error),
) (bool, error) {
	s := subject{listed.TenantID, listed.SubjectID}
	unlock := k.lock(s)
	defer unlock()
	wk, err := k.cfg.Keys.Get(ctx, s.tenant, s.id)
	if errors.Is(err, ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("crypto: load key for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	if !needs(wk) {
		return false, nil
	}
	h, err := k.unwrap(ctx, wk)
	if err != nil {
		return false, err
	}
	before := h.KeysetInfo().GetPrimaryKeyId()
	if h, err = change(h); err != nil {
		return false, fmt.Errorf("crypto: rotate key for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	blob, err := k.wrap(ctx, h, uri, s)
	if err != nil {
		return false, err
	}
	now := k.cfg.Now()
	if wk.KEKURI != uri || wk.KEKVersion != version {
		wk.RewrappedAt = now
	}
	rotated := h.KeysetInfo().GetPrimaryKeyId() != before
	if rotated {
		wk.RotatedAt = now
	}
	wk.KEKURI, wk.KEKVersion, wk.Keyset = uri, version, blob
	err = k.update(ctx, wk)
	if errors.Is(err, ErrKeyNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("crypto: store key for tenant %q subject %q: %w", s.tenant, s.id, err)
	}
	if rotated {
		// New writes on this replica must use the new primary now.
		k.Evict(s.tenant, s.id)
	}
	return true, nil
}

// batches runs do over list's batches until a batch is short or holds only
// keys this run has already handled. A handled key (written, skipped or
// failed) is not retried in the same run, so the loop always ends. Failed
// keys still match the listing, so each batch asks for that many more, and
// a run gets past any number of failures.
func (k *Keyring) batches(
	ctx context.Context, list func(limit int) ([]WrappedKey, error), do func(WrappedKey) (bool, error),
) (int, error) {
	var (
		done int
		errs []error
		seen = map[string]bool{}
	)
	for {
		if err := ctx.Err(); err != nil {
			return done, errors.Join(append(errs, err)...)
		}
		limit := k.cfg.BatchSize + len(errs)
		batch, err := list(limit)
		if err != nil {
			return done, errors.Join(append(errs, fmt.Errorf("crypto: list keys: %w", err))...)
		}
		fresh := false
		for _, wk := range batch {
			if seen[wk.SubjectID] {
				continue
			}
			seen[wk.SubjectID], fresh = true, true
			wrote, err := do(wk)
			switch {
			case err != nil:
				errs = append(errs, err)
			case wrote:
				done++
			}
		}
		if len(batch) < limit || !fresh {
			return done, errors.Join(errs...)
		}
	}
}
