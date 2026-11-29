# The `intents` template

Renders a tenant's `ktiro-intents` repository: the records ktiro keeps in git
([ADR 0003](../../docs/adr/0003-git-is-the-source-of-truth-for-records.md)), linted in CI by `ktiro lint`. For the
bitwise-media-group tenant it renders `bitwise-media-group/ktiro-intents`.

Every file with template syntax ends in `.tmpl` and is the only kind that renders, which is
[`template.yaml`](../../docs/records/template.md)'s default `render` allowlist. Everything else under `files/` is copied
byte for byte and is linted in this repository as it is.

The rendered CI caller pins `<org>/github-workflows` and `.mise/` mounts `<org>/toolchain`, so the template `requires`
the `toolchain` and `workflows-github-actions` templates: onboarding renders those, into their own repositories, first.

## Inputs

| Input                           | Example                                             | Used for                                                     |
| ------------------------------- | --------------------------------------------------- | ------------------------------------------------------------ |
| `tenant.org`                    | `bitwise-media-group`                               | The README, the toolchain submodule URL, the CI caller       |
| `tenant.name`                   | `bitwise-media-group`                               | The tenant's slug (`Tenant` `spec.slug`), in the README      |
| `product`                       | `ktiro`                                             | The tenant's first product, in the README                    |
| `license.holder`                | `Bitwise Media Group Ltd.`                          | Every license header, and the toolchain's `license_holder`   |
| `license.spdx`                  | `MIT`                                               | Every license header                                         |
| `license.year`                  | `2026`                                              | Optional: the year in the license headers                    |
| `ktiro.version`                 | `v0.1.1`                                            | The ktiro CLI that mise installs and CI runs `ktiro lint` on |
| `toolchain.ref`                 | `v4.2.0`                                            | The `.mise/` submodule's tag, recorded in `.gitmodules`      |
| `workflows.ref`/`workflows.sha` | `v8.5.0`/`8227860743622e23d8ed2bc059841bedac2e668f` | The reusable CI workflow's SHA pin and its tag comment       |

The schema in `template.yaml` is the contract. [`examples/bitwise-media-group.yaml`](examples/bitwise-media-group.yaml)
holds the first tenant's inputs.

## What it renders

| File                            | Notes                                                                                    |
| ------------------------------- | ---------------------------------------------------------------------------------------- |
| `README.md`                     | How the repository works, the layout, starting an intent, lint, and what never goes here |
| `intents/.gitkeep`              | The records directory, empty: the bootstrap migrates real intents in                     |
| `policy.md`                     | A placeholder with no frontmatter until the `policy.md` schema (review item 6) is agreed |
| `mise.toml`                     | The toolchain's common tasks, and the ktiro CLI pinned through mise's github: backend    |
| `tasks.toml`                    | `lint-records` (`ktiro lint`) and a `lint` rollup that adds it to common's checks        |
| `Makefile`                      | The one-line forwarder to mise                                                           |
| `.gitmodules`                   | The toolchain at `.mise/`, with the tag recorded as `branch` for Renovate                |
| `.github/workflows/ci.yaml`     | A thin caller of the org's reusable CI, pinned by SHA, with `coverage: false`            |
| `.gitignore`, `.prettierignore` | The toolchain's outputs; the house bun fmt ignores plus `intents/`                       |
| `.markdownlint-cli2.yaml`       | The house markdownlint config plus `intents/**`                                          |

The prose linters skip `intents/`. ktiro and its agents write the records, so a formatter that rewraps them would fail
CI on output ktiro cannot control, and `ktiro lint` is their contract.

## Installing ktiro in CI

The rendered `mise.toml` pins the CLI as `"github:bitwise-media-group/ktiro" = "<ktiro.version>"`, the form the
toolchain pins its own first-party CLIs in. mise's github: backend downloads the release archive for the host,
`ktiro_<version>_<os>_<arch>.tar.gz` (`.zip` on windows), which ktiro's GoReleaser config publishes with
`checksums.txt`, SBOMs, cosign bundles and a build-provenance attestation. Nothing is compiled and nothing goes through
the Go module proxy. The reusable CI installs every mise pin with `--locked`, so `ktiro lint` runs on exactly the
archive `mise.lock` records, like every other linter. The rendered `mise.toml` also exempts the pin from the toolchain's
release-age cooldown, so a ktiro release reaches lint at once.

This needs a **ktiro release with binaries**: v0.1.1 or later. v0.1.0 has no assets, so a pin on it cannot install.

The template does not render `mise.lock`: it cannot know a release's checksums ahead of time, so the repository owns its
lockfile. The bootstrap creates it (below) and Renovate keeps it current with the pin. A template update that stops
rendering a file deletes it only while it is exactly as rendered, and reports a conflict that keeps the repository's
copy if it has changed. A repository rendered from an earlier version of this template therefore either loses its old
`mise.lock` (still the go-backend lock it was rendered with, which the new pin makes stale anyway) or keeps it as a
conflict ("deleted upstream, modified here"). Either way, run `mise lock github:bitwise-media-group/ktiro` after the
update and commit the result; after a conflict, keep the file and remove `mise.lock` from the `conflicts` list in
`.ktiro/template.lock`. From then on the engine never touches `mise.lock`: it is no longer a file the template produces.

## Bootstrapping

Rendering cannot create a gitlink, so the onboarding step adds the toolchain submodule after rendering:

```sh
ktiro template render --from-dir templates/intents --inputs inputs.yaml --out ktiro-intents
cd ktiro-intents
git init -b main
git submodule add --name toolchain https://github.com/<org>/toolchain.git .mise
git -C .mise -c advice.detachedHead=false checkout --quiet <toolchain.ref>
mise trust --all
mise lock github:bitwise-media-group/ktiro
git add -A
git commit -m "chore: render ktiro-intents from the ktiro intents template"
```

Then create the repository on the forge, install the tenant's ktiro GitHub App on it, and push.

- `--name toolchain` is required. The rendered `.gitmodules` already declares `[submodule "toolchain"]`; without the
  name, `git submodule add` appends a second entry named `.mise`. With it, the file is left exactly as rendered.
- `git submodule add -b <ref>` does not work for a tag (`-b` accepts only branches), so the tag is checked out after the
  add. The rendered `branch = <toolchain.ref>` is what lets Renovate's `git-submodules` manager propose newer tags.
- After the bootstrap, Renovate moves the gitlink and the `branch` line together. A template update re-renders
  `.gitmodules` from the recorded inputs, so it never moves the submodule back.
- `mise lock` runs once, here, and writes `mise.lock` with the ktiro archive's URL and checksum for each platform the
  toolchain locks (linux x64 and arm64, macOS arm64; add others with `--platform`). Name the tool: a bare `mise lock`
  also rewrites the toolchain's own lockfile inside `.mise/`. From then on Renovate updates the lockfile with the pin.
