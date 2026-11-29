// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package crypto is ktiro's application-level envelope encryption
// (docs/adr/0006): Tink AEAD with a KEK per tenant wrapping a DEK per
// subject.
//
// # Keys
//
// Each tenant's KEK is a KMS key named by its Tenant's spec.kms.keyURI, in
// the gocloud.dev form (gcpkms://…, awskms://…); ParseKeyURI maps it onto
// tink's. GCPKMS and AWSKMS reach the services with ambient credentials
// (Workload Identity, IRSA), and FakeKMS stands in for both in tests and
// local development. KEKProviders routes a URI to the provider for its
// scheme.
//
// Each subject (a person, or the tenant itself for tenant secrets) has a
// tink AES-256-GCM keyset as its DEK, stored by a KeyStore as a WrappedKey:
// the keyset encrypted by the tenant's KEK with associated data
// ktiro.dek.v1|tenant_id|subject_id, so a wrapped key moved to another
// tenant or subject does not unwrap.
//
// # Columns
//
// Keyring.Encrypt and Keyring.Decrypt encrypt a column value under its
// subject's DEK, bound by AAD to tenant_id|subject_id|table|column|pk, each
// field escaped (\ as \\, | as \|) so the encoding is injective. The keyring
// creates a DEK on a subject's first Encrypt, never on Decrypt, and caches
// unwrapped DEKs for Config.CacheTTL, at most Config.CacheSize of them.
//
// # Shredding
//
// Keyring.Shred deletes the subject's wrapped DEK and evicts it, so every
// copy of the subject's ciphertexts is unreadable: Decrypt fails with
// ErrKeyNotFound, or ErrShredded when a Config.Shredded ShredChecker says
// so. With a ShredChecker, Encrypt for a shredded subject also fails with
// ErrShredded rather than minting a fresh DEK; without one, it mints one.
//
// # Rotation
//
// Two jobs, each idempotent, batched and resumable, for a controller to run
// on a schedule from one process at a time:
//
//   - Keyring.Rewrap re-wraps each DEK whose recorded KEK version is not the
//     current one. The version is the KEKVersioner's token when the provider
//     has one (Cloud KMS: the primary CryptoKeyVersion name), otherwise
//     gen/<Config.KEKGeneration>/<a hash of the KEK URI>; either changes when
//     the tenant's KEK URI does.
//   - Keyring.Rotate adds a new primary key to each keyset older than a
//     given age. Older keys stay, so existing ciphertexts still decrypt.
//
// # Stores
//
// A KeyStore that is also a KeyInserter makes first-use creation safe across
// processes; a KeyUpdater keeps a job from bringing back a key another
// process shredded; and Rotate needs a RotationLister. MemoryKeyStore is all
// of them.
package crypto
