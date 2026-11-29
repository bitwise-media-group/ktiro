# `evidence.yaml`

What a business reviewer saw: recorded proof of the dark-deployed change, pinned to the deployment it was captured
against. The `results-accepted` gate pins this file. The contract is
[`schemas/records/evidence.schema.json`](../../schemas/records/evidence.schema.json).

Screenshots and video of a production surface can show real customer data, so the blobs never enter git. They live in
the tenant's content-addressed evidence store, encrypted under the tenant subject's key, and this file pins each by
digest ([ADR 0009](../adr/0009-evidence-blobs-outside-git.md)).

## Example

```yaml
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Evidence
intent: "0128"
deployment:
  path: intents/0128-invoice-zip-export/deployments/001-production.yaml
  digest: sha256:4e1f0a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7
items:
  - id: E1
    kind: video
    title: Year-end export
    caption: Choose a range, request the ZIP, open it; files sort by date.
    surface: portal
    covers: [O1, O2]
    blob:
      uri: evidence://bitwise-media-group/sha256:9c1e2d3f4a5b6c7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f
      digest: sha256:9c1e2d3f4a5b6c7d8e9f0a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f
      mediaType: video/webm
      bytes: 4821933
    captured: { by: { agent: evidence }, method: browser, viewport: 1440x900, theme: light }
  - id: E4
    kind: docs-preview
    title: Export guide
    caption: The new "Export a year" section.
    surface: docs
    covers: [O1]
    preview: { site: ktiro, deploy: 20261129101500-3e1a9c0, against: live }
```

## Items

| Field      | Notes                                                                                                                                                              |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `id`       | `E1`, `E2`, ...; unique in the file                                                                                                                                |
| `kind`     | `screenshot`, `video`, `http-exchange` or `log` carry a `blob`; `docs-preview` carries a `preview`                                                                 |
| `surface`  | `portal`, `email`, `docs`, `api` or `cli`                                                                                                                          |
| `covers`   | The outcome ids the item demonstrates; required, and each must exist in `intent.md`                                                                                |
| `before`   | Marks a before shot, naming the after item it is compared with                                                                                                     |
| `blob`     | `evidence://<tenant>/<digest>`, the digest again, media type and size; the blob is outside git                                                                     |
| `captured` | The evidence agent, the `method` (`browser`, `computer-use`, `visual-test`), the committed `script` a visual test ran, and the viewport and theme for visual items |
| `preview`  | A non-live docs deploy (`<yyyymmddhhmmss>-<sha>`), shown diffed against `live` or another deploy                                                                   |

## Rules

- **The evidence agent** captures it after the dark deployment, for the business reviewer, so they can approve or reject
  from what is in front of them. It is blind to the implementation, like the review agent: it works from `intent.md`'s
  outcome rubric and shows each outcome as a user would meet it.
- **How it captures.** Web and API surfaces: a driven browser or computer use against the dark deployment. Native apps
  (iOS, macOS): visual tests (XCUITest, snapshot tests) that the planner adds as a slice and engineering writes, so the
  capture code is reviewed and merged like any test; the evidence agent runs them against the built artifact and curates
  the results. Anything the agent writes for itself stays scratch.
- **As whom.** A seeded synthetic review account per product, with the flag on, through a short-lived session ktiro's
  tools broker. The agent never holds a credential, and real customer data stays out of evidence.
- People never upload evidence. The controller stores the blobs, then writes this file through the outbox.
- `covers` is required on every item, but not every outcome needs evidence: criteria that are not visible are graded by
  tests in `runs/technical.md`.
- `deployment` pins the deployment record the evidence was captured against; lint checks the path is one of this
  intent's deployments and warns when the digest no longer matches.
- `docs-preview` items are viewed in ktiro's review screens with the changes highlighted; the hosting behind them is
  planned work.
