# 0003. Git is the source of truth for records

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

The intent lifecycle produces records: the intent with its outcome rubric, the plan, the questions agents raise and the
answers people give, gate decisions, run reports, and the tenant's policy. Each is a decision that a person or an agent
made. People need to read them, review changes to them, and see their history. The prototype models them in
`ui/src/types.ts`, and the existing `intents` repository already keeps 33 intents (the patchy port work) as Markdown
files, linted by `intents/scripts/intentlib.py`.

The agents themselves (kagent resources, system prompts and skills) are configuration that ships to a cluster through
GitOps.

ktiro also has to be usable for its own work before any server exists. Dogfood stage A, after M1, has people and local
Claude Code working intents with nothing more than git and the `ktiro` CLI.

## Decision

**Git is authoritative for records.** Each tenant has two repositories, rendered from the `intents` and `agents`
templates ([0007](0007-templates-as-signed-oci-artifacts.md)):

- **`ktiro-intents`** holds the records:
  - per intent: `intent.md`, `plan.md`, `hil/` (`NNN-question.md` and `NNN-gate.md`) and `runs/<phase>.md`;
  - `policy.md` for the tenant;
  - a CI caller that runs `ktiro lint`.
- **`ktiro-agents`** holds the agents:
  - kagent `v1alpha3` `Agent`, `AgentTemplate` and `ModelConfig` resources;
  - a `system.md` per agent;
  - one `SKILL.md` per skill, in the existing `skills` format.

For bitwise-media-group these are `bitwise-media-group/ktiro-intents` and `bitwise-media-group/ktiro-agents`.

**Each record has a JSON Schema** in `schemas/records/`, and `ktiro lint` validates against it. The schemas are agreed
one at a time in the M1 review loop (`intent.md`, `plan.md`, the two `hil/` files, `runs/<phase>.md`, `policy.md`, the
evidence manifest). Their fields are not fixed by this ADR.

**ktiro writes to git through an outbox and a GitHub App.** ktiro never writes to a repository while handling a request.
It queues the change in the `outbox` table in PostgreSQL ([0004](0004-postgresql-runtime-state-minimal-crds.md)), and
the controller commits it through the tenant's GitHub App installation ([0005](0005-multi-tenancy-from-day-one.md)). The
outbox table lands in M3; the commit path lands in M5, and its retry and conflict semantics are designed there.

**People write to the same repositories.** From dogfood stage B, a question or a gate can be answered by committing to
`hil/` directly, or through `ktiro answer` and `ktiro gate`.

**PostgreSQL keeps a projection of git, not a second copy of the truth.** The controller syncs the repositories into the
projection (M5). Where they disagree, git wins.

**Records hold no personal data.** They refer to people by an opaque subject id, which the UI resolves from Postgres
([0004](0004-postgresql-runtime-state-minimal-crds.md), [0006](0006-application-level-envelope-encryption.md)).

## Consequences

### Positive

- Every decision has history, a diff and a review, using tools people already have.
- Stage A works with git, CI and the CLI alone, so ktiro can track its own work from M1.
- A tenant's records are portable: the repositories are the export.
- `ktiro-agents` can be reconciled as manifests without the churn of intent records.

### Negative

- Writes are asynchronous. The UI has to show a change as pending until the outbox commit lands.
- Commits from people and from the outbox can collide, so the outbox has to rebase or retry (M5).
- Every record write goes through the GitHub API, so ktiro is bound by its rate limits and availability.
- Anything personal, or anything that changes often, cannot live in a record. That is why the data placement rule in
  [0004](0004-postgresql-runtime-state-minimal-crds.md) exists.

### Follow-ups

- M1: the schema review loop, `internal/records`, `ktiro lint`, `ktiro new intent`, and the `intents` and `agents`
  templates.
- M1 bootstrap: render both repositories for bitwise-media-group. A person creates them on GitHub, installs the ktiro
  GitHub App and pushes. A one-off script converts the 33 existing intents into the new schema.
- M5: git sync into the projection, and outbox commits through the GitHub App.

## Alternatives considered

- **PostgreSQL as the source of truth, with git as an export.** Rejected: it loses review and history for the very
  things people most need to review, and stage A could not start until a server and a database were running.
- **CRDs as records, as patchy keeps its pipeline state.** Rejected: records are long Markdown documents that people
  edit and review, and the Kubernetes API gives them neither history nor review.
- **Records inside each product repository.** Rejected: a tenant has many repositories (the demo tenant has eight), and
  intents span them.
- **One repository for records and agents.** Rejected: the agents repository is an input to deployment, and the records
  repository is the record of work. They change at different rates and are reconciled differently.
- **ktiro writing to git synchronously from the request.** Rejected: a forge outage or a rate limit would then fail the
  request, and there would be no single place that retries.

## Links

- The record types in `ui/src/types.ts`, and the [README](../../README.md) for the lifecycle they support
- The existing [intents] repository and its `scripts/intentlib.py`
- `bitwise-media-group/ktiro-intents` and `bitwise-media-group/ktiro-agents`, created in the M1 bootstrap

[intents]: https://github.com/bitwise-media-group/intents
