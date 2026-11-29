# The engineering agent

Serves: Engineering. Model class: `deep` (the `ktiro-deep` ModelConfig).

| File         | What it is                                                                       |
| ------------ | -------------------------------------------------------------------------------- |
| `system.md`  | The system prompt, which kustomize turns into the ConfigMap `engineering-prompt` |
| `agent.yaml` | The kagent `AgentTemplate` and `Agent`, on the `ktiro-claude` Harness            |

## Skills

In `skills/`, and shipped to the agent in the skills bundle:

- `mise-toolchain`
- `go-service`
- `preact-ui`
- `expand-contract-migrations`
- `docs-site`
- `benchmarks`
- `ask-for-help`

## Missing

The system prompt and the skills above are complete for M1. Still to come:

- `workspace`: fetch the slice's SHA-pinned source artifact into the actor and build and upload the changeset (M4, a
  port of `patchy-workspace` from patchy's kagent PoC). The system prompt already relies on it.
