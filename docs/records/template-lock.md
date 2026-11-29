# `.ktiro/template.lock`

The record, in a rendered repository, of every template rendered into it or adopted by it: which version, from where, on
which channel, verified against which signer, and with which inputs. `ktiro template update` reads it to re-render the
version the repository came from and three-way merge the newer one, so the repository keeps its own changes. ktiro
writes it, sorted by template name; it is never edited by hand. The contract is
[`schemas/template/template-lock.schema.json`](../../schemas/template/template-lock.schema.json); the manifest it
records renders of is [`template.yaml`](template.md).

## Example

acme's `toolchain` repository, rendered from the stable channel of the published `toolchain` template:

```yaml
# Written by ktiro template render and update. Do not edit by hand.
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: TemplateLock
templates:
  - name: toolchain # the template's metadata.name, one entry per template
    version: 1.3.0 # the release rendered, from the artifact's tag
    digest: sha256:9b0e4c1d2a3f405162738495a6b7c8d9e0f1a2b3c4d5e6f708192a3b4c5d6e7f # the OCI manifest digest
    source: oci://europe-west2-docker.pkg.dev/example/platform/templates/toolchain
    channel: stable # what a plain `ktiro template update` follows
    trust: # the only signer an update accepts
      identityRegexp: ^https://github\.com/bitwise-media-group/ktiro/\.github/workflows/release\.yaml@refs/heads/main$
      issuer: https://token.actions.githubusercontent.com
    inputs: # what both versions re-render with; references only, never secrets
      project:
        url: https://github.com/orgs/acme/projects/3
      tenant:
        org: acme
    inputsHash: sha256:fb347c5d27c76d2342e6843e1b8b64f6b05ee50bac0e344cda049dc5fce20464
```

bitwise's own `toolchain` repository, which is the template's baseline and is adopted rather than rendered:

```yaml
# Written by ktiro template render and update. Do not edit by hand.
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: TemplateLock
templates:
  - name: toolchain
    version: 1.3.0
    digest: sha256:9b0e4c1d2a3f405162738495a6b7c8d9e0f1a2b3c4d5e6f708192a3b4c5d6e7f
    source: oci://europe-west2-docker.pkg.dev/example/platform/templates/toolchain
    channel: stable
    trust:
      key: gcpkms://projects/example/locations/europe-west2/keyRings/release/cryptoKeys/templates
    adopted: true
    inputs:
      project:
        url: https://github.com/orgs/bitwise-media-group/projects/1
      tenant:
        org: bitwise-media-group
    inputsHash: sha256:49fc33bba0dd3c8a66f1e2c4f3823cca025e299e710d93d39d14cba345ff2133
```

## Fields

| Field                  | Notes                                                                                                                 |
| ---------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `name`                 | The template's `metadata.name`; unique in the lock                                                                    |
| `version`              | The template version rendered: the artifact's tag, or the manifest's `metadata.version` (else `0.0.0-dev`)            |
| `digest`               | The OCI manifest digest for an artifact; the tree digest of `template.yaml`, `files/` and `baseline/` for a directory |
| `source`               | `oci://<registry>/templates/<name>`, a signed artifact, or `dir:<path>`, a local directory                            |
| `channel`              | `oci://` only, optional: `edge` or `stable`, the channel the artifact was resolved through                            |
| `trust`                | `oci://` only: `{identity \| identityRegexp, issuer \| issuerRegexp}` (keyless) or `{key}`                            |
| `adopted`              | `true` for a repository that is the template's baseline; absent otherwise                                             |
| `inputs`, `inputsHash` | The inputs rendered with, and the sha256 of their canonical JSON (sorted keys, no whitespace or HTML escaping)        |
| `conflicts`            | The paths the last update left in conflict, until they are resolved and the list removed                              |

A `dir:` entry has no `channel` and no `trust`. `trust.key` is a `gcpkms://` or `awskms://` key URI, or a PEM public key
file's path as it was given. Trusted material, such as a `--trusted-root`, is not part of the trust and is not recorded.

## Rules

- **Inputs never hold secrets.** The lock is committed, so the inputs are in plain text in the repository's history.
  Templates take references (a Secret's name, a KMS key URI), never values. The inputs hold no personal data either.
- **The lock is written by ktiro.** `ktiro template render`, `update` and `adopt` write it; parsing rejects an entry
  whose `inputsHash` does not match its `inputs`, because inputs edited by hand would make an update re-render the base
  with inputs it was never rendered with.
- **Updates follow the recorded channel and source.** A plain `ktiro template update [target]`, with no `--from-dir`,
  `--channel` or `--ref`, moves to the newest signed release on the entry's `channel` of the entry's `source`. An entry
  picked by tag or digest records no channel, so its update needs `--channel`. `--channel` overrides the recorded
  channel and records the new one; `--ref` names the repository when the lock holds several templates, or moves a `dir:`
  entry onto a published version.
- **Updates trust the recorded signer, and only it.** Render records the signer it verified with: the trust flags given,
  or by default ktiro's release workflow on `main`. An update verifies both the base and the next version against the
  entry's `trust` alone, so a version signed by anyone else is refused, even one that would verify against other trust.
  Trust flags that name a different signer are an error naming both. `--accept-new-signer`, with the new signer's flags,
  verifies the next version against them instead and records them; the base is still verified against the old signer.
- **An adopted template is checked, never updated.** bitwise's own `toolchain` and `github-workflows` repositories are
  the templates' baselines, so rendering them would only produce copies of themselves. `ktiro template adopt` renders
  the template into a scratch tree and checks the repository matches it byte for byte on every rendered path (files the
  template does not produce are ignored); on a match it writes an entry with `adopted: true`, and on any mismatch it
  fails and lists the paths that differ. `ktiro template update` refuses an adopted entry ("`<name>` is adopted: this
  repository is the template's baseline"), and `ktiro template diff` repeats the byte-for-byte check, so CI can run it.
- **Lint warns about `dir:` sources.** `ktiro lint` reads an intents repository's lock, when it has one, and warns about
  every entry rendered from a local directory: "`<name>` is rendered from a local directory; move it to a published
  version with ktiro template update --ref oci://…". Only a published, signed version can follow a channel. A lock that
  does not parse is an error.
- **Conflicts move the lock anyway.** After a conflicted update the entry is at the new version, because the tree holds
  its changes, and `conflicts` lists what is left to resolve.
