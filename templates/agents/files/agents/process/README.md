# The process agent

Serves: The factory. Model class: `deep` (the `ktiro-deep` ModelConfig).

| File         | What it is                                                                   |
| ------------ | ---------------------------------------------------------------------------- |
| `system.md`  | The system prompt, which kustomize turns into the ConfigMap `process-prompt` |
| `agent.yaml` | The kagent `AgentTemplate` and `Agent`, on the `ktiro-claude` Harness        |

## Skills

In `skills/`, and shipped to the agent in the skills bundle:

- `ask-for-help`

## Missing

The system prompt is deliberately short, and these skills from ktiro's agent catalogue are not written yet. Add each one
under `skills/` and to `agent.yaml`'s `skills` before the agent goes live:

- `friction-mining`
- `skill-authoring`
- `toolchain`
- `workflow-authoring`
