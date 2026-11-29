---
name: go-service
description:
  House conventions for changing a Go service or CLI, covering the cmd and internal layout, wrapped errors and
  sentinels, log/slog, context threading, small consumer-side interfaces, doc comments, table-driven tests with fakes,
  envtest for Kubernetes APIs, and fuzzing parsers. Use when an engineering agent implements or changes Go code, adds a
  package, handler, controller or migration in a Go repository, or writes Go tests.
---

# Go services

Match the repository first. Its existing code, its `AGENTS.md` and its linters (`golangci-lint` and `govulncheck`
through `mise run lint`) outrank anything here.

## Layout

- `cmd/<binary>/` holds only `main`: flag wiring and a call into `internal/`.
- `internal/<package>/` holds the code, one responsibility per package, named for what it provides (`store`, `template`,
  not `utils`). Each package has a `doc.go` with its package comment.
- `api/<version>/` holds Kubernetes API types, with generated deepcopy code and CRD manifests produced by the
  repository's codegen task.

## Code

- **Errors**: wrap with context, `fmt.Errorf("load manifest: %w", err)`. Export sentinels
  (`var ErrNotFound = errors.New(...)`) for conditions callers branch on, and check them with `errors.Is` or
  `errors.As`. Never compare error strings.
- **Logging**: `log/slog` with structured attributes, passed in rather than global. Log at the boundary that handles an
  error, not at every layer it passes through. Never log secrets, tokens or personal data.
- **Context**: the first parameter of anything that does I/O or may block. Respect cancellation, and never store a
  context in a struct.
- **Interfaces**: small, defined where they are consumed, not beside their implementation. Accept interfaces, return
  concrete types.
- **Doc comments** on every exported identifier, starting with its name.
- Prefer the standard library: `net/http`, `encoding/json`, `slices`, `maps`. Add a dependency only when the slice needs
  it, and say why in your report.
- Concurrency: every goroutine has an owner that waits for it. Shared state is guarded or confined to one goroutine.

## Tests

- **Table-driven**, with `t.Run` subtests named for the case. Use the standard library's comparisons, or the
  repository's existing assertion helper.
- **Fakes over mocks**: hand-written implementations of the small interfaces above. Use `httptest` for HTTP.
- **envtest** for anything that talks to the Kubernetes API, such as CRD validation or controllers. Those suites skip
  without `KUBEBUILDER_ASSETS` and run through the repository's envtest task.
- **Golden files** for rendered output, with an update flag the repository already uses.
- **Fuzz targets** (`FuzzXxx`) with a seed corpus for parsers of untrusted input.
- A bug fix starts with a test that fails before the fix.

## Security

Validate input at the boundary. Use parameterised queries, never string-built SQL. Use `os.Root` or equivalent for paths
derived from input. Check authorisation per request and per tenant.
