# `runs/<phase>.md`

The report of an agent's work in one phase of an intent: what it produced, what it cost, and, from technical review on,
how the intent's outcome rubric graded. Gates pin these reports (`technically-sound` pins `runs/technical.md`,
`outcome-confirmed` pins `runs/operate.md`), so they are what an approver reads. The frontmatter's contract is
[`schemas/records/run.schema.json`](../../schemas/records/run.schema.json).

There is one file per phase, overwritten each time the phase runs again with `attempt` incremented. Earlier attempts
stay in git history, and a gate pins the commit and digest of the attempt its approver saw.

## Example

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Run
intent: "0128"
phase: technical
attempt: 2
agent: orchestrator
result: succeeded
usage:
  turns: 212
  tokens: { input: 1840000, output: 96000 }
  costUsd: 7.42
  interruptions: 1
  hoursBlocked: 3.5
verdicts:
  review: { verdict: pass, summary: "Small, well-tested change.", findings: [] }
  security:
    verdict: concern
    summary: One low finding; accepted.
    findings:
      - severity: low
        text: The archive size is not capped before streaming.
        at: bitwise-media-group/ktiro@3e1a9c0d4b5e6f708192a3b4c5d6e7f8091a2b3c:internal/export/zip.go:88
outcome:
  - { id: O1, status: pending, evidence: canary }
  - { id: O2, status: passing, evidence: TestZipEntriesSortByInvoiceDate }
adrs:
  - { adr: "bitwise-media-group/ktiro:docs/adr/0004-postgresql-runtime-state-minimal-crds.md", result: pass }
---

# Technical run

## Summary

What the approver at `technically-sound` needs: the verdicts, anything accepted, and what is left for operate.
```

## Common fields

| Field              | Required                  | Notes                                                                                                                               |
| ------------------ | ------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `intent`, `phase`  | always                    | `phase` matches the filename                                                                                                        |
| `attempt`          | always                    | Starts at 1; each re-run overwrites the file and increments it                                                                      |
| `agent`            | always                    | The agent that ran the phase, usually the orchestrator                                                                              |
| `result`, `reason` | always / unless succeeded | `succeeded`, `failed` or `abandoned`; `reason` says why it did not succeed                                                          |
| `usage`            | always                    | Totals: turns, tokens, cost, how many interruptions, and hours blocked on people                                                    |
| `sessions`         | retained tenants          | `{archive, digest}` pointers to the session transcripts ([ADR 0008](../adr/0008-hil-conversations-in-a-compliance-hold-archive.md)) |

`usage.interruptions` and `usage.hoursBlocked` put the cost of each stop in front of the approver: ktiro's aim is to
need fewer of them over time.

## Phase-specific blocks

Each phase requires its own blocks and allows no other phase's.

| Phase                  | Blocks                                                                                                                                                                                                                               |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `defining`, `planning` | `produced`: the repo, commit, path and digest of the `intent.md` or `plan.md` written                                                                                                                                                |
| `engineering`          | `slices`: every plan slice's status (`done`, `split`, `merged`, `skipped`), its pull requests, and a `deviation` note unless done                                                                                                    |
| `technical`            | `verdicts` (review and security, each `pass` or `concern` with findings), `outcome` grading; optional `adrs`, `adrProposals`                                                                                                         |
| `business`             | `deployment` (the pinned [dark deployment](deployment.md) reviewed), `evidence` (the pinned [`evidence.yaml`](evidence.md))                                                                                                          |
| `operate`              | `exposure` (ramp steps, final percentage, burn-in, status), `deployments` (the pinned ramp and rollback deployments, in order), `metrics` (canary against control), final `outcome` grading; optional `valueObserved`, `flagRemoval` |

## Rules

- The controller writes the file through the outbox when a phase run ends; agents never push.
- Pinned paths (`produced`, `deployment`, `deployments`, `evidence`) are relative to the repository root, as gate
  subjects are.
- `outcome` grades `intent.md`'s rubric by id: each id exists there, and a technical run grades every criterion
  (`pending` for those the canary checks in operate). `intent.md` itself never records a result.
- `slices` names every slice of the plan revision the run executed, under the plan's deviation rule.
- `adrProposals` are net-new ADRs; each is agreed or rejected by a person through an interruption, whose number it
  records.
- The body is an H1 `<Phase> run` (for example `Technical run`), then `## Summary`, and optionally `## Notes`, with the
  same plain-text rule as `intent.md`.

## What is not here

Per-call usage, every tool call and model turn, the pull requests' live check status, and canary telemetry beyond the
summary: PostgreSQL, and the archived session transcripts for retained tenants.
