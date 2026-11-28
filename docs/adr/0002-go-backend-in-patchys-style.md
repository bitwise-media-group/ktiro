# 0002. A Go backend in patchy's style

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

ktiro is a clickable Preact, Bun and Tailwind prototype on demo data. A small Bun server, `server.ts`, serves the built
page, and the `Dockerfile` and `patchy.yaml` publish it. The real system needs:

- a controller that reconciles a `Tenant` resource and drives kagent's resources;
- a lifecycle state machine over PostgreSQL;
- KMS envelope encryption;
- OCI pull and signature verification;
- GitHub App calls;
- an API for the UI.

The code that moves from patchy ([0001](0001-ktiro-replaces-patchy.md)) is Go. patchy's controllers use
controller-runtime, its tests use envtest, and it builds on the shared [toolchain]'s `go` archetype. patchy's
status-server already embeds a Bun-built UI: `internal/web` embeds `ui/dist` under the `withui` build tag and falls back
to a stub without it.

## Decision

**The backend is Go, in patchy's style.** That means:

- a Go module at the repository root;
- controller-runtime for controllers, and envtest for tests against a real kube-apiserver;
- controller-gen for the CRDs, following patchy's `hack/codegen.sh`;
- the toolchain's `go` archetype in `mise.toml`, with the bun tasks in `tasks.toml`, mirroring patchy's `mise.toml` and
  `tasks.toml`.

**Three binaries:**

| Binary                 | Milestone | Job                                                                                                     |
| ---------------------- | --------- | ------------------------------------------------------------------------------------------------------- |
| `cmd/ktiro`            | M0 on     | The CLI: `lint`, `new`, `template build\|pull\|verify\|render\|diff\|update`, later `answer` and `gate` |
| `cmd/ktiro-controller` | M5        | Git sync into the Postgres projection, the lifecycle state machine, the outbox, the forge, sessions     |
| `cmd/ktiro-server`     | M6        | The API, server-sent events and OIDC; embeds the UI and replaces `server.ts`                            |

The packages behind them are `api/v1alpha1` (the `Tenant` CRD) and `internal/{records,template,oci,store,crypto}`, with
`internal/lifecycle` in M5 and `internal/session` in M4. `schemas/` holds the published JSON Schemas.

**The UI moves to `ui/`.** `src/`, `build.ts`, `dev.ts`, `index.html` and `screenshot.ts` move there in M0. Bun builds
it, and the Go binary embeds the bundle under the `withui` build tag. A bare `go build` compiles a stub without the UI,
as patchy's `internal/web` does. The demo mode stays behind a build flag. The UI switches from the demo store to the API
in M6.

**Nothing that is deployed breaks in the meantime.** Through M0 to M5 the `Dockerfile` and `patchy.yaml` keep building
the same prototype image from `server.ts`. `ktiro-server` replaces it in M6.

## Consequences

### Positive

- Code moved from patchy drops in with its tests and conventions intact.
- The same toolchain, lint, CI tasks and codegen as patchy, so one set of habits covers both repositories.
- envtest can check kagent manifests server-side, as patchy's `hack/kagent-poc/scripts/validate.sh` does.
- One binary serves the API and the UI. There is no separate static host to deploy or sign.

### Negative

- Two toolchains in one repository. CI has to build and test both Go and the bun UI.
- The lifecycle rules in `ui/src/priority.ts` and `ui/src/store.ts` are ported to Go in M5. While the demo mode exists,
  the same rules live in two languages.
- The UI bundle has to be built before a `withui` Go build, so the build order matters in `make build` and in the
  release.

### Follow-ups

- M0: the contracts commit (the `go.mod`, the move to `ui/`, the archetype switch) and the `skeleton` agent (the cobra
  CLI, the `Tenant` CRD, controller-gen and envtest wiring).
- M6: `ktiro-server` replaces `server.ts`, and the `Dockerfile` changes with it.

## Alternatives considered

- **A TypeScript backend that grows out of `server.ts`.** Rejected: the code moving from patchy is Go, and the
  Kubernetes tooling ktiro relies on (controller-runtime, controller-gen, envtest) is Go. ktiro would have to rewrite
  the moved code and give up envtest.
- **A separate container, or a separate repository, for the UI.** Rejected: the UI and the API change together, and
  embedding gives one signed artifact. patchy's status-server already works this way.
- **Always embed the UI.** Rejected: a bare `go build` would then need a bun build first. The `withui` tag keeps Go
  builds and tests independent of the UI, as in patchy.

## Links

- [patchy] (`mise.toml`, `tasks.toml`, `hack/codegen.sh`, `internal/web/embed_ui.go` and `embed_stub.go`)
- The shared [toolchain] and its `go` archetype
- This repository's [`mise.toml`](../../mise.toml), [`tasks.toml`](../../tasks.toml), [`Dockerfile`](../../Dockerfile)
  and [`patchy.yaml`](../../patchy.yaml)

[patchy]: https://github.com/bitwise-media-group/patchy
[toolchain]: https://github.com/bitwise-media-group/toolchain
