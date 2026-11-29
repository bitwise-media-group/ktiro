---
name: plan-writing
description:
  Write a ktiro plan.md exactly to its record format, covering frontmatter per plan.schema.json, parallel slices with
  dependsOn only where needed, full outcome coverage, targets with base commits, the intentDigest, an honest assessment,
  adrChanges, and a revision bump on replan, plus the Approach and Risks body. Use when a planner writes or revises a
  plan, fixes a plan.md that ktiro lint refused, or replans after a deviation or a changed intent.
---

# Writing `plan.md`

`plan.md` sits beside `intent.md` in `intents/<id>-<slug>/`. Its frontmatter's contract is ktiro's
`schemas/records/plan.schema.json`. The frontmatter is what software reads: the orchestrator dispatches from the slice
graph, lint checks coverage before the `plan-approved` gate, and the merge lane reads the targets and their order. The
body is what people read.

## Frontmatter

```yaml
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Plan
intent: "0128" # matches the directory
revision: 2 # 1 for the first plan; +1 on every replan
intentDigest: sha256:9f2c4b1e0d8a7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b
author: { agent: planner }
targets:
  - repo: bitwise-media-group/ktiro
    base: 3e1a9c0 # the commit you surveyed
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
```

- **`intentDigest`** is the sha256 of the exact bytes of `intent.md` you planned against, written `sha256:` followed by
  64 lowercase hex digits. Compute it over the file as committed, for example with `sha256sum intent.md`.
- **`targets`** has one entry per repository, each with the `base` commit you surveyed (7 to 64 hex digits). Each target
  is one of the intent's `repositories`.
- **`slices`**: `id` (`S1`, `S2`, ...), `repo` (one of the targets), `summary` (at most 200 characters), `turns`, and
  `covers` (outcome ids) are required. `changes` (predicted paths or globs) and `dependsOn` (slice ids) are optional.
- **`mergeOrder`** lists repositories when there is more than one target and the order matters. **`rollout.flag`** is
  the flag the change ships dark behind.
- **`assessment`** is required (the `risk-assessment` skill). **`adrChanges`** is optional (the `adr-lookup` skill).
- No other fields.

## Slices

- **Parallel by default.** Add `dependsOn` only when a slice consumes another's result: an API shape, a migration, a
  generated client, a library release. A shared file is not a dependency. Reshape the slices instead.
- **One repository each,** and small enough for one engineering agent to finish and test alone. A slice over about 80
  turns usually splits.
- **Cover every outcome.** Every outcome id in `intent.md` appears in some slice's `covers`, and every `covers` id
  exists. Lint fails an uncovered outcome.
- **No cycles,** and unique ids. Lint checks both.
- `changes` is a prediction that helps the orchestrator and reviewers. It is not a write scope.

## Body

```markdown
# Plan: Export a year of invoices as one ZIP

## Approach

## Risks

## Alternatives
```

- An H1 `Plan: <intent title>`, then `## Approach` (how the slices deliver the outcomes, and why they are cut this way)
  and `## Risks` (what could fail, and what in the plan contains it). `## Alternatives` is optional. Any other H2 fails
  lint.
- The plain-text rule applies: no HTML comments, `<details>` or invisible characters.

## Replanning

Overwrite the file and increment `revision`. Refresh every target's `base` and the `intentDigest`. Keep slice ids that
mean the same work, and give new work new ids. Start `## Approach` with what changed since the last revision and why.
The new revision goes back through the `plan-approved` gate. After that gate is decided `changes-requested`, replan the
same way to address the decision's note: a new gate opens on the new revision, and you never decide it yourself.

## Never in this file

Who approved the plan, which policy rule let it auto-skip, turns actually spent, sessions, pull requests, checks or
progress per slice. Those are gate records and runtime state.
