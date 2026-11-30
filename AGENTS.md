# Agent orientation

A quick map of this repository, so a new session can act without exploring it again. The decisions behind it are in
[`docs/adr/`](docs/adr/README.md); the record contracts are in [`docs/records/`](docs/records/) and
[`schemas/records/`](schemas/records/). ktiro's own work is tracked as intents in `bitwise-media-group/ktiro-intents`.

## What this is

ktiro is an intent-driven software factory (module `github.com/bitwise-media-group/ktiro`). An intent moves through
defining, planning, engineering, technical review, business review and operate, run by agents on kagent, with people
deciding at gates and answering interruptions. It replaces patchy ([ADR 0001](docs/adr/0001-ktiro-replaces-patchy.md)).

- **Git holds decisions** (records in a tenant's intents repository), **PostgreSQL holds runtime state**, and personal
  data never enters git: people appear as opaque subject ids
  ([ADR 0003](docs/adr/0003-git-is-the-source-of-truth-for-records.md),
  [ADR 0004](docs/adr/0004-postgresql-runtime-state-minimal-crds.md)).
- Agents hold no credentials and never push; code leaves an agent only as a changeset the controller validates.
- The UI under `ui/` is still the demo-data prototype; the Go binaries take over milestone by milestone.

## Layout

```text
cmd/ktiro/          the CLI, kept thin: hands off to internal/cli.Execute
api/v1alpha1/       the Tenant CRD; `mise run codegen` regenerates deepcopy and manifests/crds/ (CI fails on drift)
internal/cli/       the cobra tree: ONE FILE PER VERB (see Conventions)
internal/records/   parse, validate, render and lint the records (intent, plan, interruption, gate, run, policy,
                    deployment, evidence) against schemas/records/
internal/template/  templates: manifest, render, lock, three-way update
internal/oci/       template artifacts over OCI: channels, pull, verify, publish (sigstore)
internal/store/     PostgreSQL: connection contract, migrations (migrations/), RLS, repositories
internal/crypto/    Tink envelope encryption under per-tenant KMS keys
schemas/            the published JSON Schemas (records, template.yaml, template.lock), embedded by Go
templates/<name>/   tenant templates; files with template syntax end in .tmpl; one release-please package each
ui/                 the Preact prototype (bun); embedded in Go binaries under -tags withui
manifests/crds/     the generated CRDs; the deployment (Flux artifact, terraform) is ktiro-app-manifests (ADR 0010)
docs/adr/           decision records; docs/records/ the record docs (their examples are tested)
hack/               build, codegen and envtest scripts, and one-off tools such as migrate-intents
```

## Conventions

- **One file per verb in `internal/cli`.** A command group's file (`template.go`) holds the group constructor and only
  the flags and helpers its verbs share; each subcommand lives in its own file named by concatenation, with no
  underscore (`templatepublish.go`, `newintent.go`), and its own `_test.go`. Underscored suffixes such as `_windows`
  become build constraints, so never use them for names. Keep CLI files short (about 300 lines): when a verb grows, move
  its logic into the package it drives (`internal/oci`, `internal/template`, `internal/records`), not into `cli`.
- Every package has a `doc.go`; every file starts with the MIT SPDX header (revive and addlicense enforce it).
- Table-driven stdlib tests, no testify; fakes over mocks. The store's tests run on embedded PostgreSQL and skip in a
  sandbox without shared memory, but fail under `CI`.
- **gopls modernizations are enforced**: `mise run fmt` applies `go fix`, and `mise run lint` fails on `go fix -diff`.
- Changing a record schema means changing `schemas/records/*.json`, its doc in `docs/records/`, and `internal/records`
  together; `TestDocsExamplesParse` checks every doc example against its schema.
- Template files containing template syntax end in `.tmpl`; everything else in a template is copied verbatim and must
  pass this repository's linters as it is.
- Conventional Commits; release-please releases the root package and each template package separately. A root release is
  a draft that GoReleaser fills with the CLI's signed archives (`.goreleaser.yaml`, run through `hack/goreleaser.sh` so
  it versions from `vX.Y.Z` and never from a `template-<name>--vX.Y.Z` tag); `mise run snapshot` builds them locally.

## Tasks

`mise run ci` is the gate (lint, test, build, docs-build); `mise run pr` adds tidy, fmt, envtest and the image check.
`mise run envtest` runs the Tenant CRD's schema tests on a real API server; `mise run codegen` regenerates from
`api/v1alpha1`; `mise run dev` serves the prototype UI.
