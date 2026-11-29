# 0009. Evidence blobs outside git

- **Status:** Accepted
- **Date:** 2026-11-29

## Context

Business review shows people the dark-deployed change: screenshots, video, HTTP exchanges and logs recorded against
production behind a flag ([`docs/records/evidence.md`](../records/evidence.md)). A production surface can show real
customer data, and recordings are large. Git is the source of truth for decisions
([0003](0003-git-is-the-source-of-truth-for-records.md)), but a blob in git history is permanent and beyond erasure, and
the data placement rule keeps personal data out of it ([0004](0004-postgresql-runtime-state-minimal-crds.md)).

## Decision

**Records pin evidence; blobs live outside git.** `evidence.yaml` lists each item with the digest of its blob, and the
`results-accepted` gate pins `evidence.yaml`, so what the reviewer saw is tamper-evident from git alone.

**One content-addressed evidence store per tenant**, addressed as `evidence://<tenant>/sha256:<hex>`. Each blob is
encrypted with Tink under the DEK of the tenant's own subject ([0006](0006-application-level-envelope-encryption.md)),
not any person's, because a screenshot is not one person's data. Agents capture evidence and the controller stores it;
people never upload it.

**Retention follows the tenant's conversation retention**
([0008](0008-hil-conversations-in-a-compliance-hold-archive.md)):

- **Retained tenants:** evidence is written to the same locked-retention archive bucket as conversations, kept for the
  same period.
- **Other tenants:** blobs are deleted 90 days after the intent's `outcome-confirmed` gate is decided. The digests stay
  in git for good, so it can still be shown what was reviewed, though not replayed.

## Consequences

### Positive

- No customer data reaches git history through evidence.
- An approval binds to exact bytes, and the bytes can be verified against the store for as long as they are kept.
- One retention setting per tenant governs conversations, transcripts and evidence alike.

### Negative

- Evidence is not reviewable offline from a clone; it needs ktiro (or the store) to view.
- For tenants without retention, evidence older than 90 days after completion can no longer be shown.
- Erasing a person does not erase them from a screenshot: the tenant key protects evidence, not a subject's. Tenants who
  need per-person erasure of recordings should retain nothing beyond the 90-day window.

### Follow-ups

- M7: the evidence store (the archive seam from 0008, plus the 90-day sweep for tenants without retention), capture by
  the operations agent, and the review screens.
- The docs-hosting intent: `docs-preview` items backed by non-live docs deploys, viewed with highlights.

## Alternatives considered

- **Git LFS.** Rejected: blobs stay reachable for as long as history does, and LFS servers rarely support erasure.
- **Encrypting evidence under the reviewer's or author's key.** Rejected: a recording is of the product, not of a
  person; shredding a reviewer must not destroy the business record.
- **Keeping evidence forever.** Rejected as a default: it is customer-facing data with no need to outlive the intent's
  review unless the tenant chose retention.

## Links

- [`docs/records/evidence.md`](../records/evidence.md) and [`docs/records/deployment.md`](../records/deployment.md)
- [0003](0003-git-is-the-source-of-truth-for-records.md), [0004](0004-postgresql-runtime-state-minimal-crds.md),
  [0006](0006-application-level-envelope-encryption.md), [0008](0008-hil-conversations-in-a-compliance-hold-archive.md)
