---
name: mise-toolchain
description:
  Work inside a repository through the shared toolchain's mise contract tasks (lint, build, test, e2e, docs-build)
  rather than calling tools directly, read the archetype from mise.toml, fix what the tasks report, and never edit
  .mise/, pins or CI to make a task pass. Use when an engineering agent starts a slice, needs to format, lint, build,
  test or build docs, sees a failing task, or wonders which command CI runs.
---

# The toolchain contract

Every repository consumes the shared toolchain as a git submodule at `.mise/`. Its contract is a set of mise tasks, and
the reusable CI workflow runs exactly those tasks, so a slice that is green locally through the tasks is green in CI.

| Task                  | What it proves                                                                                                 |
| --------------------- | -------------------------------------------------------------------------------------------------------------- |
| `mise run lint`       | Every check-mode static analysis: the language's linters, prose, license headers, shell, workflows, containers |
| `mise run build`      | The repository builds: binaries, bundles, images (without publishing)                                          |
| `mise run test`       | Tests with coverage                                                                                            |
| `mise run e2e`        | End-to-end tests, where the repository defines them                                                            |
| `mise run docs-build` | The docs site builds; it skips when there is no `zensical.toml`                                                |

`mise run fmt` applies the formatters and license headers. `mise run pr` is the full local gate: fmt, lint, test, build,
docs-build and any repo-local extras. `make <task>` is the same as `mise run <task>`.

## Before you change anything

- Read the root `mise.toml`: its `[task_config] includes` name the archetype (`go`, `node`, `python`, `swift`,
  `terraform`, `containers`, or common only). A repo-local `tasks.toml` included last redefines tasks, often `lint` and
  `build`, and adds others such as `codegen` or `envtest`. `mise tasks` lists them all.
- Run `mise run lint` and `mise run test` once on the base commit. A failure that is already there is not yours: note it
  in your report, and do not fix it inside your slice unless it blocks you.

## While you work

- Run `mise run fmt` before `lint`, so that formatting findings never reach review.
- After changing generated sources (API types, CRDs, clients), run the repository's codegen task. CI treats a dirty tree
  after codegen as drift.
- Run the smallest task that proves what you changed, then the full contract before you hand over. Every task that
  exists must be green.

## Never

- **Edit `.mise/`.** It is the shared toolchain, at a pinned tag. A fix there is an intent against the toolchain
  repository.
- **Bump a pin, a lockfile or the submodule,** or change a linter's configuration, ignore file or exceptions file,
  unless the slice's purpose is exactly that.
- **Silence a finding** with an inline disable, a skipped test or a loosened threshold to make a task pass. Fix the
  cause. If you are sure a finding is a false positive, say so in your report with the evidence.
- **Call a tool around its task** (for example `go test` with flags the task does not use) to get a different answer.
  Use the underlying tools to investigate, but the task is the verdict.
