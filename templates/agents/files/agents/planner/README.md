# The planner agent

Serves: Planning. Model class: `deep` (the `ktiro-deep` ModelConfig).

| File         | What it is                                                                   |
| ------------ | ---------------------------------------------------------------------------- |
| `system.md`  | The system prompt, which kustomize turns into the ConfigMap `planner-prompt` |
| `agent.yaml` | The kagent `AgentTemplate` and `Agent`, on the `ktiro-claude` Harness        |

## Skills

In `skills/`, and shipped to the agent in the skills bundle:

- `repo-survey`
- `plan-writing`
- `adr-lookup`
- `risk-assessment`
- `ask-for-help`

## Status

The system prompt and skills are complete for M1. Tool names on the `ktiro` MCP server are settled in M4 and M5, so the
prompt and skills describe ktiro's tools by what they do rather than by name.
