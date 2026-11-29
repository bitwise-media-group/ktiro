---
name: merge-set
description:
  Assemble and hand over one intent's merge set, the pull requests across every repository the plan targets that merge
  together through ktiro's merge lane, in the plan's mergeOrder. Use when an orchestrator finishes engineering and
  prepares technical review, checks whether an intent is ready to merge, handles a merge conflict or a moved base
  commit, or orders merges across repositories.
---

# The merge set

An intent's **merge set** is every changeset its slices produced, one pull request per target repository, merged
together as one unit. ktiro's **merge lane** merges one intent at a time across every repository (the lane width is the
tenant's policy), so two intents never interleave half-merged. You prepare the merge set. You never merge it.

## Ready means

- Every slice in `plan.md` has delivered a changeset, and the controller has accepted it. The controller validates each
  changeset against the plan and pushes it to a branch with the tenant's GitHub App.
- Each target repository has exactly one pull request for the intent, carrying every slice for that repository.
- Every check on every pull request is green, and the toolchain contract tasks passed in each slice's report.
- Technical review passed: the review and security verdicts, and the outcome grades.
- Every deviation is recorded in `runs/engineering.md`.

Ask ktiro's tools for the state of the pull requests and checks. They are projected from the forge into PostgreSQL and
never written into a record.

## Order

With one target, there is nothing to order. With several, `plan.md`'s `mergeOrder` sets the order. Producers go first: a
schema migration before the code that needs it, a library before its callers, an API before its clients. If `mergeOrder`
is missing and the order matters, ask the planner for a revision rather than guessing.

## When the base moves

The plan's `targets[].base` is the commit each repository was planned against. If a target's main has moved by merge
time:

- **A clean rebase with green checks** needs nothing more from you.
- **A conflict** goes to an engineering sub-agent for the slices it touches, with the new base. The fix is a new
  changeset, reported as a deviation.
- **Moved far enough to invalidate the plan**, such as files deleted or an ADR changed: replan.

## Dark by default

When the plan has `rollout.flag`, check that every behavioural change is behind it, off for customers, before the merge
set enters the lane. Business review sees the change live behind the flag, and operations ramps it later.
