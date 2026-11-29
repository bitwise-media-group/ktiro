# Security Policy

## Reporting a vulnerability

Please report vulnerabilities privately via
[GitHub Security Advisories](https://github.com/bitwise-media-group/ktiro/security/advisories/new). Do not open public
issues for security reports.

## Threat model (summary)

ktiro is an intent-driven software factory. It keeps each tenant's records in git, its runtime state in PostgreSQL, and
runs coding agents on kagent against the tenant's repositories. The security surface is the isolation between tenants,
the credentials that reach the forge and model providers, what agents can change, the personal data ktiro holds, and the
integrity of what it publishes and deploys. ktiro defends against:

- **Cross-tenant access.** Every tenant table enforces PostgreSQL row-level security (`FORCE ROW LEVEL SECURITY`) for a
  non-owner application role that cannot bypass it, and an unset tenant reads no rows. Each tenant has its own
  namespace, GitHub App installation, agentgateway audience and KMS key
  ([ADR 0005](docs/adr/0005-multi-tenancy-from-day-one.md)).
- **Credential exposure to agents.** Agents hold no credential of any kind. Model and tool traffic goes through ktiro's
  agentgateway, which holds the provider credentials and checks a per-session token; code leaves an agent only as a
  changeset that ktiro validates and pushes itself ([ADR 0001](docs/adr/0001-ktiro-replaces-patchy.md)). The agent
  runtime lands in M4; until then no agent runs.
- **Exposure of personal data.** People appear in git only as opaque subject ids. Profiles, conversations and evidence
  are encrypted in the application under per-subject (or per-tenant) keys wrapped by a per-tenant KMS key, with the AAD
  binding each ciphertext to its tenant, subject, table, column and row; deleting a subject's key crypto-shreds them
  ([ADR 0006](docs/adr/0006-application-level-envelope-encryption.md),
  [ADR 0008](docs/adr/0008-hil-conversations-in-a-compliance-hold-archive.md),
  [ADR 0009](docs/adr/0009-evidence-blobs-outside-git.md)).
- **Hidden content in records.** Records must be plain, visible text: `ktiro lint` rejects HTML comments, `<details>`
  blocks and invisible or bidirectional Unicode, because an approver reads every byte and an agent reads bytes an
  approver might not see. A gate approval binds to the exact digest of what was approved.
- **Tampered templates and artifacts.** Templates, images and manifests are published as signed OCI artifacts (keyless
  Sigstore, or a KMS key). `ktiro template` verifies a template's signature against the signer recorded in the
  repository's lock before rendering or updating, and refuses a different signer unless explicitly accepted; clusters
  verify images and manifests with Kyverno before admission.

Out of scope: the repositories ktiro operates on and the model providers themselves; a compromise of the release
workflow's signing identity, of a tenant's KMS key, or of the GitHub organisation; and a compromise of the cluster ktiro
runs in. The prototype under `ui/` serves demo data only and holds no tenant data.

## Code scanning triage

CodeQL findings are triaged in [`security/code-scanning/index.md`](security/code-scanning/index.md), with a report per
finding recording why it was dismissed or how it was remediated.
