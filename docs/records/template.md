# `template.yaml`

A template's manifest: what a template is called, the inputs it takes, the baseline repository it builds on, and which
of its files go through the template engine. It sits at the root of `templates/<name>/`, beside `files/` (the template's
own files) and, in a built template, `baseline/` (the baseline repository, vendored by `ktiro template build`). The
contract is [`schemas/template/template.schema.json`](../../schemas/template/template.schema.json); the decision behind
templates is [ADR 0007](../adr/0007-templates-as-signed-oci-artifacts.md). What a render records in the rendered
repository is [`.ktiro/template.lock`](template-lock.md).

## Example

The `toolchain` template's own manifest, less its long header comment, annotated:

```yaml
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Template
metadata:
  name: toolchain # templates/toolchain, release-please component template-toolchain, OCI repository templates/toolchain
  description: A tenant's toolchain repository, the mise task library its repositories mount at .mise/.
  version: 0.0.0 # x-release-please-version
# vendored into baseline/ at build time; Renovate bumps ref
baseline:
  git: https://github.com/bitwise-media-group/toolchain
  ref: v4.2.0
# literal substitutions in the baseline's text files; each `to` is rendered against the inputs first
rewrites:
  - from: "project-url: https://github.com/orgs/bitwise-media-group/projects/1"
    to: "project-url: {{ .Project.Url }}"
  - from: bitwise-media-group/toolchain
    to: "{{ .Tenant.Org }}/toolchain"
# no render: the default, ["**/*.tmpl"], applies (and this template has no files/ anyway)
# a JSON Schema for the inputs document, closed at its root
inputs:
  type: object
  additionalProperties: false
  required: [tenant, project]
  properties:
    tenant:
      type: object
      additionalProperties: false
      required: [org]
      properties:
        org:
          description: The tenant's organisation on the forge, which owns the rendered toolchain repository.
          type: string
          pattern: "^[A-Za-z0-9]([-A-Za-z0-9]*[A-Za-z0-9])?$"
          maxLength: 39
    project:
      type: object
      additionalProperties: false
      required: [url]
      properties:
        url:
          description: The org-level GitHub project the add-to-project caller adds new issues to.
          type: string
          pattern: "^https://github\\.com/orgs/[A-Za-z0-9-]+/projects/[0-9]+$"
```

The `workflows-github-actions` template adds `exclude` to its baseline, and `buildSystem`:

```yaml
buildSystem: github-actions
baseline:
  git: https://github.com/bitwise-media-group/github-workflows
  ref: v8.5.0
  exclude: ["security/**"] # bitwise's own triage reports: never delivered to a tenant
```

The `intents` and `agents` templates have no baseline, only `files/`, and require the two repositories their CI and
`.mise/` point at:

```yaml
requires: [toolchain, workflows-github-actions]
```

## Fields

| Field                | Notes                                                                                                                    |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `apiVersion`, `kind` | `ktiro.bitwisemedia.uk/v1alpha1`, `Template`                                                                             |
| `metadata.name`      | A DNS label: the template's directory, release-please component (`template-<name>`) and OCI repository; keys the lock    |
| `metadata.version`   | Optional semver, kept current by release-please. A published artifact's tag wins; a directory without one is `0.0.0-dev` |
| `inputs`             | A JSON Schema (draft 2020-12) for the inputs document, whose root must be `type: object`, `additionalProperties: false`  |
| `baseline.git`       | The baseline repository's `https://` URL                                                                                 |
| `baseline.ref`       | The tag, branch or full commit SHA vendored                                                                              |
| `baseline.exclude`   | Optional doublestar globs, relative to the baseline's root, of files a tenant never receives                             |
| `rewrites`           | Literal `from` and `to` pairs applied to the baseline's text files; needs `baseline`                                     |
| `render`             | The glob allowlist, relative to `files/`, of the files that go through `text/template`; default `["**/*.tmpl"]`          |
| `requires`           | Optional: templates, by name, a tenant must already have rendered into their own repositories; never the template itself |
| `buildSystem`        | Workflows templates only: the build system their workflows target, such as `github-actions`                              |

## What a render does

1. **The baseline, less `baseline.exclude`.** `ktiro template build` fetches `baseline.git` at `baseline.ref` and
   vendors its regular files into `baseline/`. Symlinks and gitlinks (submodules) are dropped and listed, because a
   template's output is plain files and the bootstrap recreates them. Paths that `baseline.exclude` matches are not
   vendored, so they are neither in the published artifact nor in any render; the render skips them too, should a
   hand-vendored `baseline/` hold them. Globs match each file's path (`**` spans directories, `*` stays within one), so
   `security/**` excludes a directory. `exclude` applies to the baseline only, never to `files/`. The baseline's own
   `.ktiro/` is always excluded: it holds that repository's lock (an adopted baseline's), never a tenant's.
2. **Plus the rewrites.** Each `from` is replaced by its `to`, rendered against the inputs, in one pass over every text
   file of the baseline. A file containing a NUL byte is binary and is never rewritten.
3. **Overlaid by `files/`.** A file under `files/` replaces the baseline's file at the same path. Files that match
   `render` go through `text/template` and lose a `.tmpl` suffix; every other file, including any with its own `{{ … }}`
   such as a GitHub Actions expression, is copied byte for byte. Without `render` the allowlist is `["**/*.tmpl"]`; a
   `render` that is present replaces that default and is not merged with it, so `render: []` renders nothing.
4. **Normalised.** File modes become 0644 or 0755, as git tracks them, and the output is sorted by path, so the same
   template and inputs always render the same bytes.

## Rules

- **Inputs are closed and capitalised.** The inputs document is validated against `inputs`, and its closed root means a
  misspelt or unknown input is an error rather than silently ignored. Templates see the inputs as `.`, with the first
  letter of every key upper-cased at every level: `tenant.org` is `{{ .Tenant.Org }}`. Two keys that collide once
  capitalised (`org` and `Org`) are an error. A template without `inputs` takes none, and accepts only an empty
  document.
- **Inputs never hold secrets.** The lock records them in plain text in the rendered repository, so a template takes a
  reference (a Secret's name, a KMS key URI), never the value.
- **Missing keys are errors.** Templates run with `missingkey=error`, so `{{ .Nope }}` fails the render. An optional
  input reads through `index`, which returns the zero value: `{{ index .Tenant "Region" | default "eu-west-1" }}`. The
  functions are a small, pure set with no file, network or environment access.
- **The digest covers `template.yaml`, `files/` and `baseline/`, and nothing else.** A directory source's digest is the
  sha256 of one line per file of those three, `<sha256 of content> <octal mode> <path>`, sorted by path, so the README,
  changelog and examples beside them can change without changing what the template renders. A published artifact's
  digest is its OCI manifest digest over the same built tree. The digest is of the tree as vendored, and the build never
  vendors an excluded path, so rebuilding at the same `baseline.ref` gives the same digest.
- **`requires` orders onboarding; rendering does not check it.** A template that lists `toolchain` needs a tenant whose
  `<org>/toolchain` already exists, because its CI or `.mise/` points at it. A render into one repository cannot see the
  others, so `ktiro template render` does not enforce it: onboarding (M6's provisioning) renders the required templates
  first, and refuses a template whose requirements a tenant has not rendered.
- Output paths must stay inside the target, and never be `.git` or `.ktiro/template.lock`.
