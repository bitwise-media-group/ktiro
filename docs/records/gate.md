# `hil/NNN-gate.md`

A gate is a planned stop at a phase boundary, and the record of the one decision made there. The frontmatter's contract
is [`schemas/records/gate.schema.json`](../../schemas/records/gate.schema.json). Gates and interruptions share one
number sequence per intent.

| Gate                | Boundary                 | Subject (the exact bytes decided on)                              |
| ------------------- | ------------------------ | ----------------------------------------------------------------- |
| `intent-accepted`   | defining to planning     | `intent.md`                                                       |
| `plan-approved`     | planning to engineering  | `plan.md`, one revision                                           |
| `ready-for-review`  | engineering to technical | the merge set's pull request heads                                |
| `technically-sound` | technical to business    | `runs/technical.md`: the review, security and outcome verdicts    |
| `results-accepted`  | business to operate      | `evidence/manifest.yaml`, with the dark-deployed version and flag |
| `outcome-confirmed` | operate to done          | `runs/operate.md`: the ramp, the burn-in and the value observed   |

## Examples

A gate a person decided:

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Gate
intent: "0128"
number: 4
gate: plan-approved
subject:
  - repo: bitwise-media-group/ktiro-intents
    commit: 7c41e2a9d0b3f4c5e6a7b8c9d0e1f2a3b4c5d6e7
    path: intents/0128-invoice-zip-export/plan.md
    digest: sha256:4e1f0a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7
summary: Two slices in one repo, behind invoice-zip-export; pSuccess 0.86, low impact.
decision:
  result: approved
  by: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ
  note: Fine. Watch the timeout risk in S1.
---

# Plan approved

## Summary

What the approver needs: the plan's shape, its risks, and what changed since the last revision.
```

A gate policy skipped:

```yaml
decision:
  result: auto-skipped
  policy: plan-approved/low-impact
  evidence: { pSuccess: 0.97, impact: minimal }
```

## Rules

- **One file per decision, never reused.** After `changes-requested`, the agent revises the subject (for example
  `plan.md` revision 3) and a new gate opens with a new number. Every approval binds to the bytes the approver saw.
- **An open gate is a file without a `decision`.** Upcoming gates are derived and have no file.
- **A person decides with `by`; policy skips with `policy` and `evidence`.** The rule id is `<gate>/<rule>` in
  `policy.md`, and `evidence` copies the values the rule read, so the reason for a skip survives later policy changes.
- **One decider per gate.** If `policy.md` ever requires a quorum, it is added as a list of approvals beside `decision`.
- **Lint:** `number` matches the filename and is unique in `hil/`; `intent` matches the directory; each subject entry
  fits its gate (the table above); a `path` with a `digest` that no longer matches the file at `HEAD` is a warning.
- **The definition seam:** an `intent-accepted` gate decided `approved` or `auto-skipped` makes lint require the
  definition fields of `intent.md`.
- Once decided the file is immutable, which git sync enforces. The body is an H1 named for the gate, then `## Summary`,
  with the same plain-text rule as `intent.md`.

## What is not here

- **The conversation** around a gate, for the same reasons as an interruption's: held encrypted per subject, sealed into
  the tenant's archive if it retains conversations, never committed. A retained gate carries a `conversation`
  `{archive, digest}` pointer ([ADR 0008](../adr/0008-hil-conversations-in-a-compliance-hold-archive.md)).
- **Runtime state:** assignment and reassignment (an open gate cycles to the next suitable person, like an
  interruption), notifications and wait time, in PostgreSQL.
