---
name: repo-survey
description:
  Survey a repository at a pinned commit before planning, covering its archetype and toolchain tasks, layout, the code
  paths an intent touches, tests, docs and ADRs, and record the SHA as the plan's base. Use when a planner starts
  planning an intent, needs to know where a change lands in an unfamiliar repository, estimates slice sizes, or
  refreshes a target's base commit for a replan.
---

# Surveying a repository

You read every repository at one pinned commit, the SHA ktiro gives you with the source artifact. That SHA becomes the
repository's `targets[].base` in `plan.md`. Never plan from a moving branch, and never mix what you read at two commits.

## In order

1. **The toolchain.** The root `mise.toml` names the archetype (`go`, `node`, `python`, `swift`, `terraform`,
   `containers`, or common only) and any repo-local `tasks.toml`. The contract tasks are `lint`, `build`, `test`, `e2e`
   and `docs-build`. Note which ones exist: every slice must keep them green.
2. **The layout.** For Go: `cmd/`, `internal/`, `api/`; for a UI, its source root; and `manifests/`, `modules/` and
   `migrations/` where present. Read the README and any `AGENTS.md` or `CLAUDE.md`. They state the repository's
   conventions.
3. **The ADRs.** List `docs/adr/` (the `adr-lookup` skill). Note those whose scope the intent touches.
4. **The paths in play.** For each outcome, find where the behaviour lives today: entry points, handlers, stores,
   schemas, the UI views. Follow the call path from the edge to storage. These paths become each slice's predicted
   `changes`.
5. **The tests.** Find the tests for those paths, how they run (unit, envtest, e2e), and how large they are. Code
   without tests makes a slice larger and riskier.
6. **The docs.** Find where the docs site describes the behaviour. A slice that changes behaviour changes those pages.
7. **Recent history.** The last commits on those paths show work in flight, recent churn, and the people (by subject id)
   who know the area.

## What to take away

For each repository: its base SHA, its archetype and contract tasks, the paths per outcome, the tests and docs to
change, the ADRs in scope, and anything that makes the change harder than it looks. Examples: no tests, a migration, a
public API, or a generated file with its own codegen task.

Write none of this into a record except through the plan: the paths go into `changes`, the difficulty into `turns` and
the assessment, and the ADRs into `## Approach` or `adrChanges`.
