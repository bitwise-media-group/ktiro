# 0010. ktiro ships as an application image

- **Status:** Accepted
- **Date:** 2026-11-29

## Context

ktiro's code, image and deployment have lived together in this repository. `manifests/{common,google}` is the Flux
artifact, `modules/google` installs it onto a cluster through the cluster module's `modules/application`, and the
`database-cnpg` component and the KMS, secret and bucket resources of
[0004](0004-postgresql-runtime-state-minimal-crds.md), [0006](0006-application-level-envelope-encryption.md) and
[0008](0008-hil-conversations-in-a-compliance-hold-archive.md) were placed there.

M4 adds ktiro's agent runtime: kagent, Agent Substrate and agentgateway. The first plan made them platform components in
[flux-manifests], mirrored by [flux-containers] (its pull request #161 merged the mirror). That plan has three problems:

- **Nothing else uses them.** A cluster that does not run ktiro would still carry their cluster-scoped CRDs,
  controllers, allowlists and IAM.
- **Their versions are ktiro's.** agentgateway ships breaking changes every minor and kagent's Agent API is `v1alpha3`.
  patchy's proof of concept validated one combination (kagent v1.0.1, Substrate v1.0.1, agentgateway v1.7.0), and ktiro
  is built against it. As platform components they would move on the platform's release, not ktiro's.
- **Deployment and code release as one.** A change to how ktiro is installed waits for a code release, and every code
  release republishes the deployment.

[patchy-app-manifests] already solves the same problem for patchy. It is patchy's application image: the cluster module
installs it through a fixed seed contract and knows nothing about patchy, and a platform release carries nothing
patchy-specific.

## Decision

**A new repository, [ktiro-app-manifests], is ktiro's application image.** It follows patchy-app-manifests' layout and
seed contract:

- `manifests/{common,google}` (later `aws`): published as the signed Flux artifact `oci://<registry>/manifests/ktiro`.
- `modules/google` (later `modules/aws`): installs it through the cluster modules' `modules/application`, with the
  `ktiro-manifests` input provider and ResourceSet, the `ktiro` Kustomization and the `ktiro-vars` ConfigMap. It also
  creates everything ktiro needs outside the cluster: KMS keys, secret containers, buckets and Workload Identity grants.
- ktiro itself is installed through `HelmRelease`s of the charts this repository publishes, in a version range that a
  ktiro-app-manifests release moves.

**ktiro-app-manifests mirrors ktiro's runtime dependencies**, with the toolchain's containers archetype that
flux-containers also uses:

- agentgateway (its CRD and controller charts), Agent Substrate (its CRD, `podcert`, `atelet` and main charts) and
  kagent (its CRD and main charts), each with every image it launches;
- published to the registry's usual paths, `oci://<registry>/charts/<entry>` and `<registry>/images/<source>`, signed by
  ktiro-app-manifests' release workflow. flux-containers never mirrors them, so no path has two publishers. Trust is
  scoped by namespace, not path, following the platform's own-image-signer contract that ktiro's namespace already uses:
  a `PolicyException` exempts the runtime's namespaces from the platform image policy, and ktiro's own policy verifies
  their images against ktiro-app-manifests' identity. Each chart's `OCIRepository` names the same signer;
- each held to one minor and moved together, in one reviewed ktiro-app-manifests release, as patchy's `versions.env`
  moved them;
- Substrate snapshots to the cloud's object store (GCS now, S3 with the EKS work in M8). Its bundled RustFS is not
  mirrored.

**This repository keeps the code and its packaging:**

- the image, built from `ui/Dockerfile` until `ktiro-server` replaces it in M6;
- two Helm charts, `ktiro-crds` and `ktiro`, published with each release, signed, to
  `oci://ghcr.io/bitwise-media-group/ktiro/charts/`. The CRDs are a chart of their own because Helm never upgrades a
  chart's `crds/`. The rest is a single chart, not patchy's split into `patchy` and `patchy-config`;
- plain kustomize under `manifests/`, for installing without Flux. It is rendered from the charts by `mise run codegen`,
  and CI fails on drift, as it already does for the CRDs that controller-gen writes.

**The platform keeps what is not ktiro's.** The CloudNativePG operator stays a platform component (flux-manifests,
mirrored by flux-containers), because any application can use it. ktiro's own `Cluster`, databases, roles and object
store move to ktiro-app-manifests. The Gateway API CRDs come from the cluster: GKE 1.37 installs bundle v1.6.2, inside
agentgateway 1.7.x's supported range of 1.4 to 1.6.

## Consequences

### Positive

- A cluster runs ktiro's runtime only when it installs ktiro, and the platform carries nothing ktiro-specific.
- ktiro's releases decide the agent runtime it was tested against.
- Installing ktiro, upgrading its runtime and changing its infrastructure are ktiro-app-manifests releases, independent
  of code releases.
- Tenants and other installs get two charts and plain kustomize, with no Flux or ktiro-app-manifests required.

### Negative

- A change that spans code and deployment takes two releases: the chart in this repository, then the range in
  ktiro-app-manifests.
- ktiro-app-manifests needs a publisher service account and a signing identity of its own, which ktiro's image policy
  must trust in each of the runtime's namespaces.
- agentgateway, kagent and Substrate install cluster-scoped CRDs and controllers, so a cluster runs at most one ktiro.
  Tenancy is inside ktiro ([0005](0005-multi-tenancy-from-day-one.md)), so one install serves every tenant.
- If another application needs agentgateway later, it moves to the platform, and ktiro-app-manifests stops mirroring it.

### Follow-ups

- A new intent ahead of M4's: bootstrap ktiro-app-manifests and move today's deployment into it unchanged
  (`manifests/{common,google}`, `database-cnpg` and `modules/google`). Then switch the demo cluster's install to the new
  module in one apply.
- Intent 0034 targets ktiro-app-manifests instead of flux-manifests.
- flux-containers reverts the agent-runtime entries that #161 added before any publish run of it goes green, so they are
  never published from there.
- cloud-accounts: the publisher service account for ktiro-app-manifests.
- This repository: the `ktiro-crds` and `ktiro` charts, the rendered `manifests/`, and the release job that publishes
  the charts.

Where 0004, 0005, 0006 and 0008 place resources in this repository's `manifests/` or `modules/google`, they now belong
in ktiro-app-manifests. The decisions themselves are unchanged.

## Alternatives considered

- **Platform components in flux-manifests, as first planned.** Rejected: see Context.
- **Keeping the deployment in this repository and adding the runtime there.** Rejected: code and deployment would
  release together, and this repository would carry eight mirrored charts and their allowlists.
- **Mirroring in flux-containers, deploying from ktiro-app-manifests.** Rejected: the platform's mirror would carry
  ktiro's dependencies and their allowlists, and a ktiro runtime upgrade would need a flux-containers release first.
- **A `ktiro` and `ktiro-config` chart split, as patchy has.** Rejected: one chart is simpler to version and to install.
- **Hand-written kustomize beside the charts.** Rejected: two hand-written forms of one deployment drift apart.

## Links

- [patchy-app-manifests] and its seed contract
- patchy's [agent runtime decision record][agent-runtime] and its [pinned versions][versions]
- agentgateway's [supported versions][agentgateway-versions]
- [0001](0001-ktiro-replaces-patchy.md), [0004](0004-postgresql-runtime-state-minimal-crds.md),
  [0005](0005-multi-tenancy-from-day-one.md)

[agent-runtime]:
  https://github.com/bitwise-media-group/patchy/blob/0256e1426e5fa149100079982f7445aef7920f5a/docs/concepts/agent-runtime.md
[agentgateway-versions]: https://agentgateway.dev/docs/kubernetes/latest/release-notes/versions/
[flux-containers]: https://github.com/bitwise-media-group/flux-containers
[flux-manifests]: https://github.com/bitwise-media-group/flux-manifests
[ktiro-app-manifests]: https://github.com/bitwise-media-group/ktiro-app-manifests
[patchy-app-manifests]: https://github.com/bitwise-media-group/patchy-app-manifests
[versions]:
  https://github.com/bitwise-media-group/patchy/blob/0256e1426e5fa149100079982f7445aef7920f5a/hack/kagent-poc/versions.env
