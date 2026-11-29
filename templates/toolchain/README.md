# The `toolchain` template

Renders a tenant's own `<org>/toolchain` repository: the mise task library every other tenant repository mounts at
`.mise/` ([ADR 0007](../../docs/adr/0007-templates-as-signed-oci-artifacts.md)). The `intents` and `agents` templates
already point their `.gitmodules` at `https://github.com/<org>/toolchain.git`, and this template is what creates that
repository. The library's contract is the mise task set `lint`, `build`, `test`, `e2e`, `docs-build` and `release`,
which is why it stays neutral about the build system.

The template has no files of its own. It is the bitwise [toolchain] at the `baseline.ref` its `template.yaml` pins,
vendored into `baseline/` at build time, with the references that should become the tenant's own rewritten. When
Renovate bumps `baseline.ref`, this package alone releases, and every tenant receives the new library as a three-way
update of their toolchain repository, which keeps their own changes.

The bitwise-media-group tenant adopts the real repository instead of rendering it. For
[its inputs](examples/bitwise-media-group.yaml) every rewrite is the identity, so the render is the baseline exactly
(the CI `templates` job checks this).

[`template.yaml`](../../docs/records/template.md) is the worked example in the template schema's documentation.

## Inputs

| Input         | Example                                                  | Used for                                                      |
| ------------- | -------------------------------------------------------- | ------------------------------------------------------------- |
| `tenant.org`  | `bitwise-media-group`                                    | `<org>/toolchain` in the docs, the README and `zensical.toml` |
| `project.url` | `https://github.com/orgs/bitwise-media-group/projects/1` | The project `add-to-project.yaml` adds new issues to          |

## Rewrites

| Rewritten                                                             | To                           |
| --------------------------------------------------------------------- | ---------------------------- |
| `bitwise-media-group/toolchain`                                       | `<tenant.org>/toolchain`     |
| `project-url: https://github.com/orgs/bitwise-media-group/projects/1` | `project-url: <project.url>` |

Everything else that names bitwise-media-group is left alone, because the tenant keeps using what bitwise publishes:

- the tools bitwise releases, `github:bitwise-media-group/patchy`, `dotty` and `evolve`, with their `mise.lock` URLs and
  checksums;
- the toolchain's own CI callers, which stay pinned by SHA to the public `bitwise-media-group/github-workflows`. Those
  SHAs exist, and a literal rewrite could not follow a new pin across baseline bumps. Pointing them at the tenant's
  `github-workflows` is a change the tenant makes, and three-way updates keep it;
- the org Renovate preset, `ff-merge`, every copyright notice and `LICENSE`.

Every `bitwise-media-group/toolchain` in the baseline is in configuration or a code block. A rewrite that changes a
line's length inside wrapped Markdown prose would make the render fail its own `lint-prose`, because `bun fmt` reflows
prose at 120 columns. The CI `templates` job renders a longer tenant org as well, to catch a baseline bump that adds
one.

## Bootstrapping

The engine writes regular files only. The vendoring step drops the toolchain's four self-hosting symlinks, and the
bootstrap recreates them after rendering:

```sh
ktiro template render --from-dir <vendored templates/toolchain> --inputs inputs.yaml --out toolchain
cd toolchain
ln -s ../archetypes .mise/archetypes
ln -s ../common .mise/common
ln -s ../config.toml .mise/config.toml
ln -s .mise/mise.lock mise.lock
git init -b main
git add -A
git commit -m "chore: render the toolchain from the ktiro toolchain template"
```

Then create the repository on the forge, push it, and tag its first release so that tenant repositories can pin it. A
template update never touches the symlinks, because the template does not produce those paths.

## Publishing

This directory is the `templates/toolchain` release-please package, component `template-toolchain`, tagged
`template-toolchain--vX.Y.Z`. release-please keeps `metadata.version` current through the `x-release-please-version`
marker. The release workflow publishes `oci://<registry>/templates/toolchain` with `ktiro template publish`, which
vendors the baseline, packs the template as a Flux OCI artifact, pushes it and signs it:

- an **edge** build, `<next version>-edge.<timestamp>.g<commit>`, on every push to `main` that changes this directory;
- a **stable** tag, `vX.Y.Z`, on the release commit, which is built there and then promoted.

Every build is signed keylessly as
`https://github.com/bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/main`. To render a published
version, pull it (`ktiro template pull`); to render this directory, build it (which vendors the baseline) first:

```sh
ktiro template build --from-dir templates/toolchain --out "$TMPDIR/toolchain"
ktiro template render --from-dir "$TMPDIR/toolchain" --inputs templates/toolchain/examples/bitwise-media-group.yaml \
  --out "$TMPDIR/out"
```

[toolchain]: https://github.com/bitwise-media-group/toolchain
