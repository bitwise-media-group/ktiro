# `deployments/NNN-<environment>.yaml`

One deployment event of an intent's merge set: what shipped, where, how its signatures were verified, the flag's
exposure at the time, and Flagger's pod-level canary result. Evidence and runs pin it rather than repeating it, so an
approver at `results-accepted` is bound to the exact artifact digests they saw running. The contract is
[`schemas/records/deployment.schema.json`](../../schemas/records/deployment.schema.json).

## Example

```yaml
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Deployment
intent: "0128"
number: 1
environment: production
strategy: dark
target: { provider: gke, cluster: patchy-app, region: europe-west2, namespace: ktiro }
artifacts:
  - name: ktiro-server
    kind: image
    ref: oci://europe-west2-docker.pkg.dev/example/platform/images/ktiro
    tag: 0.2.0-edge.20261129101500.g3e1a9c0
    digest: sha256:7a3c0d9e8f1b2a4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4
    source: { repo: bitwise-media-group/ktiro, commit: 3e1a9c0d4b5e6f708192a3b4c5d6e7f8091a2b3c }
    signature:
      identity: https://github.com/bitwise-media-group/ktiro/.github/workflows/release.yaml@refs/heads/main
      issuer: https://token.actions.githubusercontent.com
      bundle: sha256:1f2e3d4c5b6a7980a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718
      verifiedBy: [kyverno, ktiro]
flag: { name: invoice-zip-export, exposure: reviewers-only }
canary: { status: promoted, steps: [10, 50, 100], analysis: "p95 +1.2%, errors flat" }
```

## Fields

| Field                   | Notes                                                                                                  |
| ----------------------- | ------------------------------------------------------------------------------------------------------ |
| `number`, `environment` | Match the filename: a per-intent sequence and the tenant's environment name                            |
| `strategy`, `rollsBack` | `dark`, `ramp` or `rollback`; a rollback names the deployment it reverts, and only a rollback does     |
| `target`                | Provider (`gke`, `eks`), cluster, optional region, namespace                                           |
| `artifacts`             | Every artifact the merge set shipped: OCI repository, tag, digest, the merged commit it was built from |
| `artifacts[].signature` | Keyless (`identity`, `issuer`) or keyed (`key`), the sigstore bundle's digest, and who verified it     |
| `flag`                  | The flag and its exposure at deploy; absent for a change with no flag                                  |
| `canary`                | Flagger's analysis: `promoted` or `rolled-back`, its steps, a one-line summary                         |

## Rules

- The controller writes the file through the outbox once Flux has applied the artifacts and Flagger has concluded. It is
  immutable; a rollback is a new deployment, so the history only grows.
- `verifiedBy` records the admission policy that enforced the signature (`kyverno`) and ktiro's own check (`ktiro`), the
  same sigstore verification as `ktiro template verify`. An auditor can answer "was this exact digest signed by our
  release workflow?" from git alone.
- Lint: `number` and `environment` match the filename; numbers are unique; `rollsBack` names an earlier deployment of
  this intent; `flag.name` equals `plan.md`'s `rollout.flag` when the plan has one (a warning).
- No personal data, so the whole record stays in git.
