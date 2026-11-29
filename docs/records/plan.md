# `plan.md`

The planner's decomposition of one intent into **slices**: independent pieces of work, each one a sub-agent can own (a
repository and a predicted set of changes). Slices run in parallel unless `dependsOn` orders them. The frontmatter's
contract is [`schemas/records/plan.schema.json`](../../schemas/records/plan.schema.json); `ktiro lint` checks it and the
rules below.

The frontmatter is what software reads: the orchestrator dispatches from the slice graph, lint checks coverage before
the plan gate, PostgreSQL tracks progress and usage per slice id, `runs/engineering.md` reports by slice, and the merge
lane reads the targets and their order. The body is what people read.

## Example

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Plan
intent: "0128"
revision: 2
intentDigest: sha256:9f2c4b1e0d8a7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b
author: { agent: planner }
targets:
  - repo: bitwise-media-group/ktiro
    base: 3e1a9c0
slices:
  - id: S1
    repo: bitwise-media-group/ktiro
    summary: Add the ZIP export job and its API
    changes: [internal/export/zip.go, internal/api/export.go]
    turns: 60
    covers: [O2]
  - id: S2
    repo: bitwise-media-group/ktiro
    summary: Portal button and progress toast
    changes: [ui/src/views/Invoices.tsx]
    turns: 40
    dependsOn: [S1]
    covers: [O1]
rollout: { flag: invoice-zip-export }
assessment:
  pSuccess: 0.86
  impact: low
  reason: One repository, no schema change, behind a flag.
---

# Plan: Export a year of invoices as one ZIP

## Approach

S1 streams the archive from the existing invoice store, so large ranges never sit in memory. S2 calls the new endpoint
and shows progress; it waits on S1 only for the API shape.

## Risks

- Very large ranges could exceed the request timeout; S1 runs the export as a job and the portal polls it.
```

## Frontmatter

| Field          | Required | Notes                                                                                                    |
| -------------- | -------- | -------------------------------------------------------------------------------------------------------- |
| `intent`       | always   | Matches the directory                                                                                    |
| `revision`     | always   | Starts at 1; a replan overwrites the file and increments it                                              |
| `intentDigest` | always   | sha256 of the `intent.md` bytes planned against; a mismatch warns that the plan is stale                 |
| `author`       | always   | `{ agent: planner }`, or `{ subject: sub_… }` when a person writes it                                    |
| `targets`      | always   | One per repository, each with the commit planned against; each is one of the intent's repositories       |
| `slices`       | always   | `id` (`S1`…), `repo` (one of the targets), `summary`, `turns`, `covers`; optional `changes`, `dependsOn` |
| `mergeOrder`   | optional | The merge set's order across repositories                                                                |
| `rollout`      | optional | The flag the change ships dark behind; enforced from M7                                                  |
| `assessment`   | always   | `pSuccess`, `impact`, `reason`: the planner's claim, which the gate policy reads                         |
| `adrChanges`   | optional | Proposed changes to existing ADRs, against a high burden of proof                                        |

## Lint rules beyond the schema

- Slice ids are unique, and `dependsOn` names existing slices without a cycle.
- Every outcome id in `intent.md` appears in some slice's `covers`, and every `covers` id exists.
- Every slice's `repo` is a target, and every target is one of the intent's `repositories`.

## Deviation during engineering

`changes` is a prediction, not a write scope. An orchestrator may split or merge slices within the same repository and
the same `covers`, and reports it in `runs/engineering.md`. Touching a repository the plan does not target, or leaving
an outcome uncovered, needs a new revision, which goes back through the plan gate.

## Body

- An H1 `Plan: <intent title>`, then `## Approach` and `## Risks`.
- Optional: `## Alternatives`. Any other H2 fails lint.
- The same plain-text rule as `intent.md`: nothing an approver cannot see.

## What is not here

- Who approved the plan, which policy rule let it auto-skip, and the approval's binding to
  `{repo, commit, path, sha256}` of these bytes: the gate record in `hil/`.
- Turns actually spent, sessions, pull requests, checks and per-slice progress: PostgreSQL.
