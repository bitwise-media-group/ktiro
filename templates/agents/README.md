# The `agents` template

Renders a tenant's `ktiro-agents` repository: ktiro's nine agents as kagent resources, with a system prompt per agent
and their skills ([ADR 0003](../../docs/adr/0003-git-is-the-source-of-truth-for-records.md)). For the
bitwise-media-group tenant it renders `bitwise-media-group/ktiro-agents`. The agents are the nine in
`ui/src/data/org.ts`.

Every file with template syntax ends in `.tmpl` and is the only kind that renders, which is
[`template.yaml`](../../docs/records/template.md)'s default `render` allowlist. The prompts, skills and per-agent
READMEs are verbatim Markdown, linted in this repository as they are.

The rendered CI callers pin `<org>/github-workflows` and `.mise/` mounts `<org>/toolchain`, so the template `requires`
the `toolchain` and `workflows-github-actions` templates: onboarding renders those, into their own repositories, first.

## kagent API

The manifests use `api.kagent.dev/v1alpha3`, the version patchy's kagent PoC pins (kagent v1.0.1, with Substrate v1.0.1
and agentgateway v1.7.0; `patchy/hack/kagent-poc/versions.env`). The kagent v1.0.1 CRDs serve only `v1alpha3` for
`Agent` and `AgentTemplate`. The resources follow the PoC's shapes, from `manifests/base/kagent/agent.yaml` and
`runtime.yaml`:

| Resource          | Name                           | Notes                                                                                |
| ----------------- | ------------------------------ | ------------------------------------------------------------------------------------ |
| `Harness`         | `ktiro-claude`                 | `claude: {}` on the tenant's Substrate WorkerPool and snapshot store                 |
| `ModelConfig`     | `ktiro-deep`, `ktiro-standard` | Anthropic at the gateway's `baseUrl`; `actorJwt` for the tenant's audience; no key   |
| `RemoteMCPServer` | `ktiro`                        | ktiro's tools, `STREAMABLE_HTTP`, with an `actorJwt`                                 |
| `EgressPolicy`    | `ktiro-workspace`              | The workspace origin, with an `actorJwt` injected as `Authorization: Bearer`         |
| `ConfigMap`       | `<agent>-prompt`               | Generated from `agents/<agent>/system.md` (key `system.md`)                          |
| `AgentTemplate`   | one per agent                  | `systemPromptFrom`, the ModelConfig for its class, the `ktiro` MCP tools, its skills |
| `Agent`           | one per agent                  | The template, the `ktiro-claude` Harness, the `ktiro-workspace` EgressPolicy         |

The orchestrator's template binds the definer, planner, engineering, review, security and operations templates as
`subAgent` tools. kagent compiles them into the orchestrator's runtime, so one intent runs in one Session.

Skills come from one digest-pinned OCI image, the skills bundle. As the PoC found, kagent rejects git and S3 skill
sources at run time. The digest lives once, in `manifests/skills-bundle.yaml`, a `local-config` ConfigMap that
kustomize's `replacements` copy into every `spec.skills[].source.oci` and then drop from the output.

## Inputs

| Input                                            | Example                                                   |
| ------------------------------------------------ | --------------------------------------------------------- |
| `tenant.org`, `tenant.name`                      | `bitwise-media-group`, `bitwise-media-group` (the slug)   |
| `namespace`                                      | `ktiro-tenant-bitwise-media-group`                        |
| `license.holder`, `license.spdx`, `license.year` | `Bitwise Media Group Ltd.`, `MIT`, `2026` (year optional) |
| `gateway.url`, `gateway.audience`                | the agentgateway's Anthropic route; the tenant's audience |
| `models.deep`, `models.standard`                 | `claude-opus-5-5`, `claude-sonnet-5-5`                    |
| `tools.url`, `tools.audience`                    | ktiro's MCP endpoint and its audience                     |
| `workspace.origin`, `workspace.audience`         | the workspace origin (exact, no path) and its audience    |
| `runtime.workerPool`, `runtime.snapshots`        | the Substrate WorkerPool; the snapshot store location     |
| `skills.oci`                                     | the skills bundle, `<repo>@sha256:<digest>`               |
| `toolchain.ref`                                  | `v4.2.0`                                                  |
| `workflows.ref`, `workflows.sha`                 | `v8.5.0`, `8227860743622e23d8ed2bc059841bedac2e668f`      |

The `deep` class runs the orchestrator, definer, planner, engineering, review, security and process agents, and the
`standard` class runs operations and knowledge, as in `org.ts`. The schema in `template.yaml` is the contract, and
[`examples/bitwise-media-group.yaml`](examples/bitwise-media-group.yaml) holds the first tenant's inputs. Its gateway,
tools and workspace endpoints are placeholders for what M4 builds when it ports the PoC, and its skills digest is all
zeros until the bundle's first build.

## Validation

Render the template, then run a server-side dry run of `kubectl kustomize` output against an envtest kube-apiserver
loaded with the PoC's pinned CRDs, as `patchy/hack/kagent-poc/scripts/validate.sh` does. That enforces the CRDs' OpenAPI
schemas and CEL rules.

## Depth

The orchestrator, definer, planner and engineering agents have full system prompts and skills. The review, security,
operations, knowledge and process agents have shorter system prompts and only the shared `ask-for-help` skill (plus
`docs-site` for knowledge). Each agent's README lists the skills still to write.

## Bootstrapping

Rendering cannot create a gitlink, so the onboarding step adds the toolchain submodule after rendering, exactly as for
the `intents` template:

```sh
ktiro template render --from-dir templates/agents --inputs inputs.yaml --out ktiro-agents
cd ktiro-agents
git init -b main
git submodule add --name toolchain https://github.com/<org>/toolchain.git .mise
git -C .mise -c advice.detachedHead=false checkout --quiet <toolchain.ref>
git add -A
git commit -m "chore: render ktiro-agents from the ktiro agents template"
```

`--name toolchain` keeps the rendered `.gitmodules` exactly as it is, and the tag is checked out after the add because
`git submodule add -b` accepts only branches. Then build and push the skills bundle and bump its digest in
`manifests/skills-bundle.yaml`, before anything applies this repository to a cluster.
