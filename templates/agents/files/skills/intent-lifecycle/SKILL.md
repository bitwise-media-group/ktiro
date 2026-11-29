---
name: intent-lifecycle
description:
  The phases and gates one ktiro intent moves through, and what the orchestrator does, dispatches and records in each
  one, from defining to done. Use when an orchestrator starts or resumes an intent, decides what the next step is,
  dispatches a phase agent, reaches a gate, handles a fast-path intent, or writes a runs/ phase report.
---

# The intent lifecycle

An intent moves through six phases, with a **gate** between each pair. The phase and gate state are never written
anywhere. ktiro derives them from the records in `hil/` and `runs/`, so a record you submit is what moves the intent.

| Phase         | Who works                       | Ends with                                                     |
| ------------- | ------------------------------- | ------------------------------------------------------------- |
| `defining`    | the definer                     | `intent.md` defined; gate `intent-accepted`                   |
| `planning`    | the planner                     | `plan.md`; gate `plan-approved`                               |
| `engineering` | one engineering agent per slice | a changeset per slice, `runs/engineering.md`                  |
| `technical`   | review and security, blind      | both verdicts and the outcome grades in `runs/technical.md`   |
| `business`    | people, on the dark deploy      | acceptance, which starts the ramp; `runs/business.md`         |
| `operate`     | operations                      | the flag at 100% and removed from the code; `runs/operate.md` |

Done is derived from the records, never written.

## Gates

People decide at a gate unless the tenant's policy (`policy.md`) lets it auto-skip. The policy reads the plan's
`assessment` (`pSuccess`, `impact`). Some decisions always need a person: business review of functional changes, net-new
ADRs, changes to an existing ADR, and breaking changes. You never approve a gate, and never argue the assessment up to
clear one.

Each gate is one record, `hil/NNN-gate.md`, holding one decision bound to the exact bytes of its subject, by repository,
commit, path and sha256. The gates are `intent-accepted`, `plan-approved`, `ready-for-review`, `technically-sound`,
`results-accepted` and `outcome-confirmed`. An open gate is a file without a decision. The conversation around a gate is
held by ktiro outside git, like an interruption's.

- **You never decide a gate.** A person decides it, or policy skips it.
- **After `changes-requested`**, the agent that owns the subject revises it (the planner bumps `plan.md`'s `revision`),
  and a new gate opens with a new number on the new bytes. A decided gate file is never reused or edited.
- Never change a subject while its gate is open: the approval would not cover what you changed.

## Each phase, as the orchestrator

1. **Acquire the phase's lease** through ktiro's tools. If it is refused, stop and report the intent as queued.
2. **Dispatch** the phase agent with the intent, the records it needs, and one task. In engineering, dispatch one
   sub-agent per slice along the `dependsOn` graph, starting with every slice that has no dependencies.
3. **Check what comes back** against the outcome rubric and the record format before you submit it.
4. **Write `runs/<phase>.md`**: what was done, the outcome ids with their evidence so far, every deviation, and every
   interruption with its resolution. Usage comes from ktiro's measurements.
5. **Release the lease**, and end the turn with what ktiro asked for.

## Going back

- **The definition changed** (a person edited `intent.md`, or an interruption changed the rubric): the plan's
  `intentDigest` no longer matches, so the planner replans.
- **The plan does not fit the work** (a new repository, or an outcome left uncovered): replan. A new `revision` goes
  back through the `plan-approved` gate.
- **Technical review raised a concern**: dispatch engineering on the slices it names, then review again.
- **Dropped or superseded**: only a person closes an intent (`closed` in `intent.md`).

## The fast path

An intent with `fastPath` makes no functional change, for example removing a fully rolled-out flag or a clean template
update. It skips business review. Every other phase, including technical review, still runs.
