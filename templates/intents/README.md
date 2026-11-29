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
| `ktiro.version`                 | `v0.1.0`                                            | The ktiro CLI that mise installs and CI runs `ktiro lint` on |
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
| `mise.toml`, `mise.lock`        | The toolchain's common tasks, and the ktiro CLI pinned through mise's go backend         |
| `tasks.toml`                    | `lint-records` (`ktiro lint`) and a `lint` rollup that adds it to common's checks        |
| `Makefile`                      | The one-line forwarder to mise                                                           |
| `.gitmodules`                   | The toolchain at `.mise/`, with the tag recorded as `branch` for Renovate                |
| `.github/workflows/ci.yaml`     | A thin caller of the org's reusable CI, pinned by SHA, with `coverage: false`            |
| `.gitignore`, `.prettierignore` | The toolchain's outputs; the house bun fmt ignores plus `intents/`                       |
| `.markdownlint-cli2.yaml`       | The house markdownlint config plus `intents/**`                                          |

The prose linters skip `intents/`. ktiro and its agents write the records, so a formatter that rewraps them would fail
CI on output ktiro cannot control, and `ktiro lint` is their contract.

## Installing ktiro in CI

The rendered `mise.toml` pins the CLI as `"go:github.com/bitwise-media-group/ktiro/cmd/ktiro" = "<ktiro.version>"`, next
to the Go it is built with, and `mise.lock` locks both. The reusable CI installs every mise pin with `--locked`, so
`ktiro lint` runs on exactly that version, like every other linter.

This needs a **tagged ktiro release**: the go backend runs `go install …@<ktiro.version>`, which resolves only a tag
that exists. Until ktiro's first release is cut, the rendered CI cannot install the CLI.

The Go pin (`1.27.4`, matching ktiro's own) and its checksums in `mise.lock.tmpl` change together.

## Bootstrapping

Rendering cannot create a gitlink, so the onboarding step adds the toolchain submodule after rendering:

```sh
ktiro template render --from-dir templates/intents --inputs inputs.yaml --out ktiro-intents
cd ktiro-intents
git init -b main
git submodule add --name toolchain https://github.com/<org>/toolchain.git .mise
git -C .mise -c advice.detachedHead=false checkout --quiet <toolchain.ref>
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
