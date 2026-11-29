# 0008. HIL conversations in a compliance-hold archive

- **Status:** Accepted
- **Date:** 2026-11-29

## Context

An interruption or a gate can involve a conversation: a person asks back, the agent answers, the options change, and
eventually someone decides. Git holds the decision ([0003](0003-git-is-the-source-of-truth-for-records.md)), but the
conversation is a poor fit for it:

- it can be long, and git records are read by approvers who should see the decision, not the transcript;
- it can carry personal data, which the data placement rule keeps out of git
  ([0004](0004-postgresql-runtime-state-minimal-crds.md));
- some tenants need it retained, unaltered, for compliance; others would rather not keep it at all.

patchy already solves the retention half for agent runs: `internal/archive` is a create-only object store over S3 and
GCS whose retention, lock and keys are the bucket's own policy, so audit guarantees never depend on patchy behaving.
ktiro also keeps the full history of agent sessions, from M4.

## Decision

**Records hold decisions only.** `hil/NNN-interruption.md` holds the question, its options and the answer or withdrawal;
`hil/NNN-gate.md` holds the subject and the decision. Neither carries the conversation. When a tenant retains
conversations, the record gains a tamper-evident pointer in the same commit as the decision:

```yaml
conversation: { archive: "archive://<tenant>/0128/hil/003/", digest: "sha256:<manifest>" }
```

**While live, a conversation is in PostgreSQL.** `conversations` (tenant, intent, the record's number, state) and
`messages`. Each message body is encrypted with Tink under a subject's DEK
([0006](0006-application-level-envelope-encryption.md)), with associated data
`tenant_id|subject_id|messages|body|<message id>`:

- a person's message under that person's DEK;
- an agent's reply under the DEK of the person whose message it answers, because replies often restate what the person
  said, so erasing the person also erases the restatement.

Agents read and write the conversation only through ktiro's tools; the UI streams it.

**Retention is a per-tenant choice, off unless chosen.**

- **Retained** (for example 7 years, the recommended period for tenants who need it): when the interruption or gate
  resolves, the controller seals the conversation once into the tenant's archive and then deletes the live rows:

  ```text
  <tenant>/<intent>/hil/<NNN>/
    conversation.jsonl.gz   one line per message: from, at, subject id, ciphertext (never plaintext)
    manifest.json           written last: sha256 and size of every object
  ```

- **Not retained:** the live rows are deleted once the decision's commit has landed, nothing is archived, and the record
  carries no `conversation` pointer.

**One archive bucket per tenant, with a locked retention period.** Locked retention is a property of a bucket (a GCS
retention policy with bucket lock, or S3 Object Lock in compliance mode with a default retention), so a per-tenant
period needs a per-tenant bucket. ktiro only ever writes, conditionally on the object not existing, as patchy's archive
does; no one, including ktiro and its operators, can delete or overwrite an object before its retention ends.

**Erasure and hold compose.** Crypto-shredding a person deletes their DEK, so their archived messages, and the agent
replies to them, become unreadable while the objects stay immutable. A `legal_hold_until` on the subject blocks
shredding while a hold is active, for when a record must stay readable.

**Agent session transcripts use the same archive and the same per-tenant setting,** under
`<tenant>/<intent>/sessions/<id>/`, from M4.

## Consequences

### Positive

- Records stay short and impersonal; approvers read decisions.
- The archive is tamper-evident twice over: the bucket refuses changes, and git pins the manifest's digest.
- Per-person erasure works on immutable storage, because erasure is a key deletion.
- A tenant that chooses no retention keeps no conversation anywhere once a decision lands.

### Negative

- A locked retention policy cannot be shortened or removed, and a bucket cannot be deleted while it holds objects inside
  their retention. Choosing retention is effectively irreversible for what is already archived.
- Switching retention on later applies to conversations that resolve afterwards; earlier ones are already gone.
- One bucket per tenant adds a resource per tenant to provisioning.
- An agent reply that answers several people is encrypted under one of them; the reply's author must pick the person it
  answers.

### Follow-ups

- M4: port `internal/archive` from patchy; add the `conversations` and `messages` tables and their repositories; seal on
  resolution through the outbox; the session transcript archive.
- M4: a per-tenant `archive` setting (the retention period, or none) on the `Tenant` CRD, and the per-tenant locked
  bucket, with ktiro's create-only grant, in `modules/google`.
- `subjects.legal_hold_until`, and `Shred` refusing while it is in the future.
- The `conversation` pointer is already an optional field of both record schemas.

## Alternatives considered

- **The conversation in the record (a `thread`).** Rejected: long, personal, and in git history forever, beyond the
  reach of erasure.
- **Retaining conversations in PostgreSQL only.** Rejected for retained tenants: a database row can be altered or
  deleted by anyone with the role, so it cannot be a compliance hold. PostgreSQL stays the live store.
- **One shared archive bucket with per-prefix retention.** Rejected: GCS applies retention per bucket, and per-object S3
  retention would make the period ktiro's behaviour rather than the bucket's policy.
- **Agent replies under the tenant's own subject key.** Rejected: a reply restating a person's words would survive that
  person's erasure.
- **Retention on by default.** Rejected: a tenant should decide to keep conversations, and the lock makes that decision
  hard to undo.

## Links

- patchy's [`internal/archive`][patchy-archive] and [`internal/runarchive`][patchy-runarchive]
- [`docs/records/interruption.md`](../records/interruption.md) and [`docs/records/gate.md`](../records/gate.md)
- [0003](0003-git-is-the-source-of-truth-for-records.md), [0004](0004-postgresql-runtime-state-minimal-crds.md),
  [0006](0006-application-level-envelope-encryption.md)

[patchy-archive]: https://github.com/bitwise-media-group/patchy/tree/main/internal/archive
[patchy-runarchive]: https://github.com/bitwise-media-group/patchy/tree/main/internal/runarchive
