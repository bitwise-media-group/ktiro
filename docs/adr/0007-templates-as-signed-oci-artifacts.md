# 0007. Templates as signed OCI artifacts

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

Onboarding a tenant creates repositories: `ktiro-intents`, `ktiro-agents`
([0003](0003-git-is-the-source-of-truth-for-records.md)), and the build setup of each product repository. Those
repositories have to stay current as ktiro and the baseline it builds on change, without a person copying files by hand,
and without losing the changes each tenant has made.

The baseline already exists. bitwise-media-group's [toolchain] is portable, because its contract is a mise task set:
`lint`, `build`, `test`, `e2e`, `docs-build` and `release`. Its [github-workflows] are specific to one build system,
GitHub Actions. Many baseline files contain `{{ … }}` of their own (GitHub Actions expressions, for example), so not
every file can go through a template engine. [dotty]'s `internal/scaffold` already renders an allowlist of files and
copies the rest byte for byte.

ktiro's image and manifests already ship as signed OCI artifacts through `patchy build` and the `patchy-publish` action,
with immutable edge tags and stable promotion ([`patchy.yaml`](../../patchy.yaml)).

## Decision

**Template sources live in `templates/<name>/`** in this repository: `intents` and `agents` in M1, `toolchain` and
`workflows-github-actions` in M2.

**Each template is its own release-please package,** with component `template-<name>` and `tag-separator: "--"`, so a
release is tagged `template-<name>--v<version>`: the organisation's convention for component tags, which its
`version-tags-only` ruleset allows to be created and its `immutable-tags` ruleset freezes. (M2 briefly used a single
`-`, believing release-please could not parse `--`; the org's skills repository releases with `--` through the same
workflow, and the ruleset refused the single-dash tags.) The root package excludes `templates/**`.

**A `template.yaml` describes each template:**

```yaml
kind: Template
inputs: {} # a JSON Schema: tenant org, forge, product and so on
baseline: # optional; vendored at build time
  git: https://github.com/bitwise-media-group/toolchain
  ref: v4.2.0
rewrites: # for example
  bitwise-media-group: "{{ .Tenant.Org }}"
render: [] # glob allowlist of files that go through the template engine
buildSystem: "" # workflows templates only
```

Files that match `render` go through the template engine. Everything else is copied verbatim, as in
`dotty/internal/scaffold`. The schema of `template.yaml` is agreed in the M1 schema review and published in
`schemas/template/`; the example above shows the fields, not their final form.

**Renovate bumps `baseline.ref`** through a custom manager on the git-tags datasource. The bump releases that template's
package alone.

**Each release publishes `oci://<registry>/templates/<name>`** with `ktiro template publish`: the Flux artifact format
that `patchy build` manifests entries use, a sigstore signature attached as an OCI referrer, immutable edge tags, and a
release that promotes the newest edge build to stable. M2 found `patchy-publish` cannot publish one version per package
without workarounds, and patchy is being deprecated ([0001](0001-ktiro-replaces-patchy.md)), so templates never depend
on it.

**Onboarding resolves, verifies, renders and locks.** ktiro resolves a channel to the newest semver tag, pulls by
digest, and verifies the sigstore bundle (found through OCI referrers) against the identity of this repository's release
workflow. It then renders the template and commits `.ktiro/template.lock`, recording the template's name, version,
digest and a hash of the inputs.

**Updates are a three-way merge.** When a new version appears, ktiro renders the old and the new versions with the
recorded inputs and applies the difference to the repository:

- a clean merge raises a **fast-path intent**;
- a conflict raises a **normal intent** for the engineering agent.

**The baseline is the bitwise `toolchain` and `github-workflows`.** The toolchain template keeps the contract task set,
so it stays neutral about the build system. The workflows template, `workflows-github-actions`, holds callers that only
run `mise run <contract task>`. Other build systems get sibling templates later.

**The bitwise tenant adopts the real repositories.** For bitwise-media-group, the real `toolchain` and
`github-workflows` repositories are the baseline. Rendering them would only produce copies of themselves, so the tenant
adopts them instead.

## Consequences

### Positive

- Templates ride the same signed supply chain as ktiro's image, verified the same way.
- A baseline bump flows on its own: Renovate opens it, release-please releases one package, and tenants receive it as an
  intent.
- Tenant changes survive updates. A conflict becomes a piece of work in the lifecycle, not a broken repository.
- The render allowlist keeps files with their own `{{ … }}` byte for byte.

### Negative

- One release-please package per template means more tags, more release pull requests and more configuration in
  `release-please-config.json`.
- Three-way updates depend on rendering old versions exactly, so a template's rendering must be deterministic for given
  inputs.
- The adopted bitwise repositories follow a different path from every other tenant's rendered ones.

### Follow-ups

- M1 `template-engine`: manifest loading, input validation, the render allowlist, `rewrites`, the lock file, the
  three-way update against a directory, and `ktiro template render|diff|update --from-dir`.
- M1 `templates-v0`: the `intents` and `agents` templates.
- M2 `template-publish`: the `toolchain` and `workflows-github-actions` templates pinned to `toolchain@v4.2.0` and
  `github-workflows@v8.5.0`, the Renovate manager, the multi-package release-please setup, and a publish job per
  package.
- M2 `oci-client`: `internal/oci` (oras-go and sigstore-go), and `ktiro template pull|verify` and `update --channel`.
- M6: tenant provisioning uses these templates.
- What adopting means for the lock file and for updates on the bitwise tenant is decided when that tenant is
  provisioned.

## Alternatives considered

- **Git template repositories, copied once.** Rejected: there is no update path, so every tenant drifts from the first
  day.
- **Pulling templates straight from git refs.** Rejected: no signature and no channels. OCI fits the supply chain ktiro
  already uses.
- **Rendering every file.** Rejected: files with their own `{{ … }}` would break, or would need escaping throughout.
- **One release for all templates.** Rejected: a bump of one baseline would release, and push an update for, every
  template.
- **Applying clean updates directly, without an intent.** Rejected: every change to a tenant's repository goes through
  the lifecycle. The fast path keeps a clean update cheap.
- **One workflows template for every build system.** Rejected: workflows are specific to a build system. Siblings keep
  each one simple while the toolchain contract stays shared.

## Links

- The bitwise [toolchain] and [github-workflows]
- [dotty]'s `internal/scaffold`, the model for the render allowlist and verbatim copy
- patchy's [build documentation][patchy-build] (`patchy build`, edge builds and promotion, `patchy-publish`)
- This repository's [`patchy.yaml`](../../patchy.yaml) and
  [`release-please-config.json`](../../release-please-config.json)

[toolchain]: https://github.com/bitwise-media-group/toolchain
[github-workflows]: https://github.com/bitwise-media-group/github-workflows
[dotty]: https://github.com/bitwise-media-group/dotty
[patchy-build]: https://github.com/bitwise-media-group/patchy/blob/main/docs/supply-chain/build.md
