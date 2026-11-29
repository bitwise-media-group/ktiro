# `intent.md`

An intent is ktiro's one artifact: a feature, a bug, a security fix and a data-integrity repair are all intents. Each
lives in its own directory of the tenant's intents repository, and `intent.md` holds the request and its definition. The
frontmatter's contract is [`schemas/records/intent.schema.json`](../../schemas/records/intent.schema.json); `ktiro lint`
checks it and the body rules below.

```text
intents/0128-invoice-zip-export/
  intent.md      the request and its definition (this record)
  plan.md        the plan
  hil/           001-interruption.md, 002-gate.md, ...: interruptions and gate decisions
  runs/          defining.md, engineering.md, ...: one report per phase run
  deployments/   001-production.yaml, ...: one record per deployment event
  evidence.yaml  what the business reviewer saw; its blobs live outside git
```

`intent.md` is close to write-once. It changes when someone edits the request or the definer refines it, never on a
lifecycle transition, so the controller's outbox commits never fight a person's edit.

## Example

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Intent
id: "0128"
slug: invoice-zip-export
title: Export a year of invoices as one ZIP
product: ktiro
author: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ
contributors: [sub_01JDX4B2C6D8E0F3G5H7J9K1MN]
repositories: [bitwise-media-group/ktiro]
dependsOn: ["0121"]
milestone: M5
tags: [billing]
classification:
  kind: feature
  reason: New customer capability; no security or data-integrity exposure in the change.
importance: normal
value: { amount: 42000, basis: Three churn-risk accounts asked for it, confidence: 0.6 }
sizing: { turns: 140, contextFit: 0.55 }
outcome:
  - id: O1
    text: A user can request a ZIP of every invoice in a date range from the portal.
    check: canary
  - id: O2
    text: Files inside the ZIP sort by invoice date.
    check: tests
---

# Export a year of invoices as one ZIP

## Request

Finance teams close their year by downloading every invoice one at a time. Let them request a single ZIP for a date
range from the portal, so year-end takes minutes rather than an afternoon.

## Out of scope

- Exports in formats other than the existing PDF invoices.
```

## Frontmatter

| Field                                                        | Required      | Written by                       | Notes                                                                   |
| ------------------------------------------------------------ | ------------- | -------------------------------- | ----------------------------------------------------------------------- |
| `apiVersion`, `kind`                                         | always        | tooling                          | `ktiro.bitwisemedia.uk/v1alpha1`, `Intent`                              |
| `id`                                                         | always        | `ktiro new intent`               | At least four digits, tenant-unique, never reused; duplicates fail lint |
| `slug`                                                       | always        | person or `ktiro new`            | Matches the directory name; immutable once defined                      |
| `title`                                                      | always        | person or definer                | Imperative, at most 100 characters; the body's H1 repeats it            |
| `product`                                                    | always        | person or `ktiro new`            | One of the Tenant's `spec.products`                                     |
| `author`                                                     | always        | person or `ktiro new`            | An opaque subject id (`sub_<ULID>`), never a name or email              |
| `contributors`                                               | optional      | person or definer                | Subject ids                                                             |
| `origin`                                                     | optional      | the raising agent                | Agent-raised intents; `finding` for security intents                    |
| `repositories`                                               | at definition | person or definer                | `owner/name` on the tenant's forge                                      |
| `dependsOn`, `fastPath`, `milestone`, `tags`                 | optional      | person or agent                  | `fastPath` skips business review                                        |
| `classification`, `importance`, `value`, `sizing`, `outcome` | at definition | definer (`importance`: a person) | Required once `hil/` records an approved definition gate                |
| `closed`                                                     | optional      | person                           | `dropped`, or `superseded` with `by`; done is derived, never written    |

The outcome rubric lives in the frontmatter so the grader can read it and `runs/` can grade it by stable id (`O1`, `O2`,
...). Its pass/fail results are never written back here.

## Body

- An H1 equal to `title`, then `## Request` (why it matters, and what someone can do once it lands).
- Optional sections, in this order: `## Context`, `## Out of scope`, `## References`. Any other H2 fails lint. Questions
  are not a section: they go to `hil/`.
- Plain, visible text only: no HTML comments, `<details>` blocks or invisible characters. A gate approver reads every
  byte, and an agent reads bytes the approver may not see.
- References are permalinks pinned to a commit.

## What is not here

Phase and gate state are derived from `hil/` and `runs/`. Everything else that changes while the intent is in flight
lives in PostgreSQL ([ADR 0004](../adr/0004-postgresql-runtime-state-minimal-crds.md)):

- the in-phase status (queued, working, waiting on a person), WIP leases and queue position;
- hours, cost and tokens per phase, summarised into `runs/`;
- pull requests and their checks, projected from the forge and linked from `runs/`;
- alert counts on a finding;
- assignments and the agent thread, of which only the questions and answers reach `hil/`.

## Migrating the patchy-port intents

The 33 intents in `bitwise-media-group/intents` convert mechanically:

| Old                           | New                                              |
| ----------------------------- | ------------------------------------------------ |
| `id: "016"`                   | `id: "0016"`                                     |
| `project`                     | `product`                                        |
| `phase: N`                    | `milestone`                                      |
| `area`                        | `tags`                                           |
| `effort: low / medium / high` | `sizing.turns: 60 / 150 / 300`                   |
| `status: done / dropped`      | derived, or `closed.state: dropped`              |
| `depends_on`                  | `dependsOn`, by id                               |
| `refs`                        | the `## References` section                      |
| `issue`                       | dropped: projections live in PostgreSQL          |
| What should change, and why?  | `## Request`                                     |
| How will we know it is done?  | `outcome`, one item per checkbox, `check: tests` |
| Isolation invariants          | `## Context`                                     |
