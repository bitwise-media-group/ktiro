# The `workflows-github-actions` template

Renders a tenant's own `<org>/github-workflows` repository: the reusable GitHub Actions workflows, and the
`patchy-publish` action, that every other tenant repository calls, pinned by SHA
([ADR 0007](../../docs/adr/0007-templates-as-signed-oci-artifacts.md)). The `intents` and `agents` templates already
call `<org>/github-workflows/.github/workflows/ci.yaml@<sha>`, and this template is what creates that repository.

Every reusable workflow runs only the toolchain's contract tasks (`mise run lint`, `build`, `test`, `e2e`, `docs-build`,
`release`), so the toolchain stays neutral about the build system. `buildSystem: github-actions` names the one this
template targets, and other build systems get sibling templates.

The template has no files of its own. It is the bitwise [github-workflows] at the `baseline.ref` its `template.yaml`
pins, vendored into `baseline/` at build time, with the references that should become the tenant's own rewritten. When
Renovate bumps `baseline.ref`, this package alone releases, and every tenant receives the new workflows as a three-way
update.

The `security/` triage reports are not delivered: they record bitwise's own findings in the upstream repository, so
[`baseline.exclude`](../../docs/records/template.md) keeps them out of the vendored baseline, and so out of the artifact
and every render.

The bitwise-media-group tenant adopts the real repository instead of rendering it. For
[its inputs](examples/bitwise-media-group.yaml) every rewrite is the identity, so the render is the upstream repository
exactly, less `security/` (the CI `templates` job checks this).

## The callers

A tenant repository installs the copy-paste callers from the render's `examples/` as `.github/workflows/`. They mirror
this repository's own workflows:

| Caller                                         | Installed as                          | Calls                                                   |
| ---------------------------------------------- | ------------------------------------- | ------------------------------------------------------- |
| `examples/ci.yaml`                             | `ci.yaml`                             | `ci.yaml`: `lint`, `build`, `test`, `e2e`               |
| `examples/release.yaml`                        | `release.yaml`                        | `release.yaml`: release-please, `release`, `docs-build` |
| `examples/release-patchy.yaml`                 | `release.yaml`, for patchy artifacts  | `release.yaml`, then `patchy-publish`                   |
| `examples/merge.yaml`, `merge-review-ack.yaml` | `merge.yaml`, `merge-review-ack.yaml` | `merge.yaml`, `merge-review-ack.yaml`                   |

Each caller's `uses:` is rewritten to `<org>/github-workflows`. Its SHA is the upstream all-zero placeholder: a caller
pins the tenant's own release of this repository
(`git ls-remote https://github.com/<org>/github-workflows refs/tags/vX.Y.Z`), which does not exist until the repository
is rendered and tagged. The `intents` and `agents` templates take that SHA as their `workflows.sha` input.

## Inputs

| Input         | Example                                                  | Used for                                                              |
| ------------- | -------------------------------------------------------- | --------------------------------------------------------------------- |
| `tenant.org`  | `bitwise-media-group`                                    | The callers' `uses:`, the `.mise/` submodule URL, the docs site links |
| `project.url` | `https://github.com/orgs/bitwise-media-group/projects/1` | The project the add-to-project workflows add new issues to            |

## Rewrites

Each `from` is anchored on its configuration or code context, never a bare slug, because a rewrite that changes a line's
length inside wrapped Markdown would make the render fail its own `lint-prose` (`bun fmt` reflows prose at 120 columns).
Code blocks in the docs match and are rewritten; prose in `README.md`, `AGENTS.md` and `docs/` keeps naming the upstream
library. The CI `templates` job renders a longer tenant org as well, to keep it that way.

| Rewritten                                                             | To                                                    |
| --------------------------------------------------------------------- | ----------------------------------------------------- |
| `project-url: https://github.com/orgs/bitwise-media-group/projects/1` | `project-url: <project.url>`                          |
| `uses: bitwise-media-group/github-workflows/`, after a space          | `uses: <tenant.org>/github-workflows/`                |
| `url = https://github.com/bitwise-media-group/toolchain.git`          | `url = https://github.com/<tenant.org>/toolchain.git` |
| `"https://github.com/bitwise-media-group/github-workflows"`           | `"https://github.com/<tenant.org>/github-workflows"`  |
| `repo_name = "bitwise-media-group/github-workflows"`                  | `repo_name = "<tenant.org>/github-workflows"`         |

The space before `uses:` keeps that rewrite out of inline code in prose. Left alone, because the tenant keeps using what
bitwise publishes: the `ff-merge` action the merge workflows pin by SHA, the org Renovate preset (`renovate.yaml`'s
`config-repo` default), and every copyright notice and `LICENSE`. The `security/` triage reports are excluded rather
than left alone (see above).

## Bootstrapping

The engine writes regular files only. The vendoring step drops upstream's `CLAUDE.md` symlink, which is not needed
(agents read `AGENTS.md` directly), and the `.mise/` gitlink never reaches `baseline/`, so the bootstrap restores it
after rendering, as for the `intents` template:

```sh
ktiro template render --from-dir <vendored templates/workflows-github-actions> --inputs inputs.yaml --out github-workflows
cd github-workflows
git init -b main
git submodule add --name toolchain https://github.com/<org>/toolchain.git .mise
git -C .mise -c advice.detachedHead=false checkout --quiet <toolchain tag>
git add -A
git commit -m "chore: render github-workflows from the ktiro workflows-github-actions template"
```

`--name toolchain` keeps the rendered `.gitmodules` exactly as it is. Then create the repository, push it and tag its
first release.

## Publishing

This directory is the `templates/workflows-github-actions` release-please package, component
`template-workflows-github-actions`, tagged `template-workflows-github-actions--vX.Y.Z`. It publishes
`oci://<registry>/templates/workflows-github-actions` with `ktiro template publish` exactly as the
[`toolchain` template](../toolchain/README.md#publishing) does: edge builds on every change, a stable tag built and
promoted on the release commit, all signed keylessly as this repository's `release.yaml`.

[github-workflows]: https://github.com/bitwise-media-group/github-workflows
