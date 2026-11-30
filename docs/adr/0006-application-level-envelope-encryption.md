# 0006. Application-level envelope encryption

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

PostgreSQL holds personal data: people's profiles, with skills, interests, availability and email
([0004](0004-postgresql-runtime-state-minimal-crds.md)). It also holds tenant secrets. The encryption has to:

- let one person's data be erased without touching anyone else's, including in backups;
- keep one tenant's keys separate from another's ([0005](0005-multi-tenancy-from-day-one.md));
- work the same on CloudNativePG, Cloud SQL and RDS, without relying on pgcrypto or on a provider's encryption;
- run on Google Cloud first and on AWS behind the same interface;
- be testable without a cloud account.

## Decision

**ktiro encrypts in the application with Tink envelope AEAD,** in `internal/crypto`.

**A KEK per tenant.** Each tenant's KEK is a Cloud KMS key, `ktiro/tenant-<slug>`, with a rotation period. The ktiro
service account can use that key and no other, through an IAM binding over Workload Identity. AWS KMS sits behind the
same interface. The providers are `gcpkms`, `awskms` and `fakekms`.

**A DEK per subject.** Each subject has a Tink AES-256-GCM keyset as its DEK, stored in `subject_keys` wrapped by the
tenant's KEK. A subject is a person, or the tenant itself for tenant secrets. A keyring caches unwrapped DEKs with a
TTL, so not every read is a KMS call.

**Associated data binds each ciphertext to where it lives:**

```text
tenant_id|subject_id|table|column|pk
```

A ciphertext copied to another row, column, subject or tenant fails to decrypt.

**Crypto-shredding.** Deleting a subject's wrapped DEK makes everything encrypted for that subject unreadable, wherever
copies of it survive. Git records refer to the subject only by its opaque id
([0003](0003-git-is-the-source-of-truth-for-records.md)), so they stay valid; the id simply no longer resolves to a
person.

**Rotation is two background jobs:**

- **rewrap:** when the KEK version changes, re-wrap each DEK under the new version;
- **rotate:** rotate the primary key of a subject's keyset. New writes use the new primary, and the older keys stay in
  the keyset to decrypt existing data.

**Tests and local development use `fakekms`.**

**Provider encryption is defence in depth only.** When ktiro runs on a managed database, the provider's CMEK is welcome,
but nothing relies on it.

## Consequences

### Positive

- Erasing a person is one row deletion, and it covers backups and replicas too.
- A tenant's data can be read only with that tenant's KMS key, so a key-access mistake stays inside one tenant.
- The same code runs on all three database providers and both clouds, and the database never sees a key or a plaintext
  value.
- `fakekms` lets every test run offline.

### Negative

- The database cannot index, search or sort encrypted columns. Anything that needs that has to be designed around it.
- Reads of uncached subjects depend on KMS being available, and each unwrap adds a KMS round trip.
- The rewrap and rotate jobs are more moving parts to operate and monitor.
- Shredding cannot be undone.

### Follow-ups

- M3 `crypto`: Tink envelope AEAD, the keyring with its TTL cache, the AAD builder, shredding, and the rewrap and rotate
  jobs; the per-tenant KMS key ring and key, and the Workload Identity binding, in `modules/google`.
- M3 is done when every encrypted column round-trips, swapping the AAD makes decryption fail, decryption fails after a
  shred, and `terraform test` passes for the KMS resources.
- Later: the `awskms` provider and its AWS resources.

## Alternatives considered

- **pgcrypto.** Rejected: the key would be handed to the database in SQL, and per-subject erasure would still need keys
  held by the application. It also ties encryption to an extension.
- **Provider CMEK or disk encryption alone.** Rejected: it protects the storage, not the data from anyone who can query
  the database. It cannot erase one person, and it differs by provider.
- **One data key per tenant.** Rejected: one person's data could then be erased only by re-encrypting everyone else's.
- **Calling KMS for every value.** Rejected: a KMS call per field is too slow and too costly. Envelope encryption makes
  one KMS call per DEK.
- **Encrypted personal data in git.** Rejected: git history cannot be shredded cleanly. The data placement rule in
  [0004](0004-postgresql-runtime-state-minimal-crds.md) keeps personal data out of git altogether.

## Links

- [Tink]
- [ktiro-app-manifests]' `modules/google`, which holds the KMS resources since
  [0010](0010-ktiro-ships-as-an-application-image.md) moved it there
- [0004](0004-postgresql-runtime-state-minimal-crds.md), [0005](0005-multi-tenancy-from-day-one.md)

[ktiro-app-manifests]: https://github.com/bitwise-media-group/ktiro-app-manifests
[Tink]: https://developers.google.com/tink
