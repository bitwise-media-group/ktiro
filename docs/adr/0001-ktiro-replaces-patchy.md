# 0001. ktiro replaces patchy

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

[patchy] is a set of Go binaries that take security findings from GitHub code scanning, SCC and Wiz, and run
investigation and remediation agents on them. Today those agents run as Kubernetes Jobs behind patchy's own egress
credential broker. patchy's [agent runtime decision record][agent-runtime] proposes replacing that sandbox with kagent
1.x on Agent Substrate, one Session per unit of work, and a patchy-owned agentgateway that holds every provider
credential. Its proof-of-concept kit is in [`hack/kagent-poc/`][kagent-poc]. The record calls the work after the gate
"Phase 2": the A2A driver (`internal/session`), the OTLP usage sink, the skills OCI artifact, a cut-over and the
deletion of the runner and broker.

ktiro needs exactly that runtime to run the intent lifecycle. In ktiro's model a security fix is an intent like any
other (see the [README](../../README.md)): it is defined, planned, engineered and reviewed through the same phases and
gates. Building the kagent runtime twice, once in patchy for findings and once in ktiro for everything else, would mean
two systems with the same runtime, the same credential boundary and the same security-sensitive push path.

## Decision

**ktiro will replace patchy.** It inherits patchy's findings intake, investigation and remediation. patchy's Phase 2
happens in ktiro, not in patchy.

**Code that ktiro needs moves out of patchy's `internal/` into ktiro.** It is not extracted into a shared module. Each
piece moves when the ktiro milestone that needs it starts:

| What                                                      | From patchy                                         | Into ktiro                                                                              | Milestone |
| --------------------------------------------------------- | --------------------------------------------------- | --------------------------------------------------------------------------------------- | --------- |
| The runtime proof of concept                              | `hack/kagent-poc`                                   | kagent v1.0.1, Substrate and agentgateway, on Postgres; agents in each tenant namespace | M4        |
| The A2A driver and the usage sink (planned, not yet code) | Phase 2 of the decision record                      | `internal/session`, and an OTLP usage sink that writes to Postgres                      | M4        |
| Changeset intake, the GitHub client and the push          | `internal/{artifact,ghclient,ghpush}`               | Changeset intake and push in the M5 lifecycle core                                      | M5        |
| Findings intake                                           | the findings integrations (code scanning, SCC, Wiz) | Findings become security intents                                                        | M8        |
| Investigation and remediation                             | patchy's finding pipeline                           | The security intent flow, plus the process agent                                        | M8        |

The destination package names for M5 and M8 are decided in those milestones' intents.

What does **not** move: the agent Jobs, `cmd/agent-runner`, `internal/agentrun`, `internal/runner`, the egress broker
and its chart resources. kagent and agentgateway replace them, which is what the decision record already planned to
delete. patchy's CRD-based pipeline state does not move either; ktiro keeps runtime state in PostgreSQL
([0004](0004-postgresql-runtime-state-minimal-crds.md)).

**The decision record's gate still applies.** M4 must pass its ten criteria on GKE, and M8 includes EKS passing the same
gate. What ktiro does if a blocking criterion fails is not decided here; it belongs to the M4 intent.

**patchy's supply chain moves into the ktiro CLI too** (amended 2026-11-29). `patchy build` and the `patchy-publish`
action package, sign, scan, mirror and promote images and Flux artifacts for every repository in the organisation, ktiro
included. ktiro must not depend on a tool it deprecates, so:

- template publishing uses `ktiro template publish` from M2 (the Flux artifact format, sigstore signing, promotion),
  never `patchy-publish`;
- the rest of `patchy build` (multi-arch images, manifests, scanning, mirroring) is ported to a `ktiro build` command
  group, and github-workflows gains a `ktiro-publish` action that the organisation's repositories move onto;
- both land before patchy is deprecated, and nothing new takes a dependency on patchy's tooling.

**Deprecation path.**

1. Until M8, patchy keeps running findings on Jobs and the broker, as it does today. Its own Phase 2 (the chart change,
   the `agent.runtime: jobs | kagent` switch, the cut-over and the deletions) is not carried out in patchy.
2. While both run, patchy keeps its copy of each package that ktiro has taken. Neither repository imports the other.
3. In M8, findings integrations raise security intents in ktiro, investigation and remediation run in the security
   intent flow, EKS passes the gate, and patchy's open findings are migrated.
4. patchy is then deprecated. The migration format and the retirement steps are written as M8 intents in
   `ktiro-intents`.

## Consequences

### Positive

- One agent runtime, one credential boundary and one push path, instead of two.
- Security work gets the lifecycle that every other intent has: WIP limits, gates, questions to people, and the outcome
  rubric.
- No shared module to version. ktiro can reshape the moved code for its own model (Postgres, tenants, the outbox)
  without keeping patchy compatible.

### Negative

- For the life of the transition, the moved packages exist twice. A fix to `ghclient` or `ghpush` in one repository has
  to be carried to the other by hand.
- patchy gets no session continuity or measured usage until its findings move to ktiro in M8.
- ktiro takes on security-sensitive code. `ghpush` is the only place a push credential exists in patchy, and ktiro has
  to keep that property.
- patchy's decision record still describes Phase 2 as patchy work.

### Follow-ups

- Point patchy's agent runtime decision record at this ADR. That is a change in the patchy repository, outside this
  directory.
- Write M4 and M8 as intents in `ktiro-intents` (dogfood stage A, after M1).
- Record the proof-of-concept evidence in ktiro once M4 runs it.
- Port `patchy build` into `ktiro build`, and replace the `patchy-publish` action with `ktiro-publish`, as intents in
  `ktiro-intents` that patchy's deprecation depends on. Until then ktiro's own image and manifests still publish through
  `patchy-publish`; its templates do not ([0007](0007-templates-as-signed-oci-artifacts.md)).

## Alternatives considered

- **Do Phase 2 in patchy and have ktiro call patchy.** Rejected: two systems would run the same runtime, and security
  findings would stay outside the intent lifecycle.
- **Extract the shared code into a Go module that both import.** Rejected. Go's `internal/` rule means the packages
  would first have to become a public, versioned API in patchy. Two consumers would pull that API in different
  directions while one of them is being retired, which would leave a shared module with a single consumer.
- **Keep both for good: ktiro for product work, patchy for security.** Rejected: in ktiro's model a security fix is an
  intent, and splitting it out would mean two lifecycles, two runtimes and two places people answer questions.
- **Rewrite the GitHub client and push path in ktiro from scratch.** Rejected: patchy's are already tested and narrow,
  and the push path is exactly where a rewrite is most likely to weaken a guarantee.

## Links

- patchy's [agent runtime decision record][agent-runtime] and its [proof-of-concept kit][kagent-poc]
- patchy's [`internal/artifact`][artifact], [`internal/ghclient`][ghclient] and [`internal/ghpush`][ghpush]
- [0002](0002-go-backend-in-patchys-style.md) (the Go backend that the moved code lands in),
  [0004](0004-postgresql-runtime-state-minimal-crds.md) (runtime state)

[patchy]: https://github.com/bitwise-media-group/patchy
[agent-runtime]: https://github.com/bitwise-media-group/patchy/blob/main/docs/concepts/agent-runtime.md
[kagent-poc]: https://github.com/bitwise-media-group/patchy/tree/main/hack/kagent-poc
[artifact]: https://github.com/bitwise-media-group/patchy/tree/main/internal/artifact
[ghclient]: https://github.com/bitwise-media-group/patchy/tree/main/internal/ghclient
[ghpush]: https://github.com/bitwise-media-group/patchy/tree/main/internal/ghpush
