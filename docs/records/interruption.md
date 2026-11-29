# `hil/NNN-interruption.md`

An interruption is an agent stopping the flow because it needs a person: a decision branch it should not take alone, low
confidence, a clarification, or a net-new ADR. ktiro aims to need fewer of them over time, and calling them
interruptions keeps that cost visible. The frontmatter's contract is
[`schemas/records/interruption.schema.json`](../../schemas/records/interruption.schema.json).

One file holds the decision: the question as asked, its options, and the answer. The conversation that led there is not
kept in git (see [What is not here](#what-is-not-here)). Interruptions and gates share one number sequence per intent
(`001-interruption.md`, `002-gate.md`, `003-interruption.md`, ...).

## Example

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Interruption
intent: "0128"
number: 3
phase: engineering
askedBy: { agent: engineering, slice: S1 }
trigger: decision-branch
header: Archive
question: Should the export stream a store-only ZIP or compress each PDF?
options:
  - label: Store only
    description: The PDFs are already compressed; streaming stays at constant memory.
    recommended: true
  - label: Deflate
    description: About 3% smaller, for about four times the CPU.
    preview: |
      zip -9 invoices-2026.zip *.pdf
    previewLang: sh
answer:
  choices: [Store only]
  note: Agreed. Revisit if CSV exports are added.
  by: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ
---

# Archive

## Context

What the agent knows, what it tried, and why it cannot decide alone.
```

## Frontmatter

| Field                       | Required         | Written by | Notes                                                                                                                              |
| --------------------------- | ---------------- | ---------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `intent`, `number`          | always           | controller | `number` matches the filename prefix                                                                                               |
| `phase`, `askedBy`          | always           | controller | `askedBy.slice` when an engineering sub-agent asks                                                                                 |
| `trigger`                   | always           | agent      | `decision-branch`, `low-confidence`, `clarification` or `new-adr`                                                                  |
| `confidence`                | low-confidence   | agent      | The agent's confidence in its recommendation                                                                                       |
| `header`, `question`        | always           | agent      | `header` at most 12 characters; `question` ends in `?`                                                                             |
| `multiSelect`, `allowOther` | optional         | agent      | Defaults `false` and `true`: free text is accepted unless the agent says not                                                       |
| `options`                   | always           | agent      | Two to four, unique labels, at most one `recommended`; revisable until answered                                                    |
| `answer`                    | once resolved    | a person   | `choices` from the current options and/or `other` free text; `by` a subject                                                        |
| `withdrawn`                 | optional         | agent      | Instead of deleting the file; never alongside `answer`                                                                             |
| `conversation`              | retained tenants | controller | `{archive, digest}` pointer to the sealed conversation ([ADR 0008](../adr/0008-hil-conversations-in-a-compliance-hold-archive.md)) |

## Rules

- The controller writes the file through the outbox; agents never push. A person records the `answer` through the UI,
  `ktiro answer`, or a direct commit.
- The agent may revise `options` in place until the interruption is answered (git history keeps earlier revisions), so
  `answer.choices` always name labels in the file. Once answered or withdrawn the file is immutable. Lint cannot see
  history, so git sync rejects a commit that breaks this.
- No answer is ever accepted on a person's behalf. An interruption that waits too long is reassigned to the next
  suitable person, and keeps cycling until someone answers; the cadence is the tenant's policy (`policy.md`).
- The body is an H1 equal to `header`, then an optional `## Context`, with the same plain-text rule as `intent.md`.

## What is not here

- **The conversation.** Any back and forth between people and the agent can be long and can carry personal data, so it
  never enters git. It is held in PostgreSQL while live, encrypted per subject, and sealed into the tenant's
  compliance-hold archive when the interruption resolves, if the tenant retains conversations; otherwise it is deleted
  once the answer lands ([ADR 0008](../adr/0008-hil-conversations-in-a-compliance-hold-archive.md)).
- **Runtime state:** who it is assigned to and why (author, skill, interest, stretch, owner), each reassignment,
  notifications and read state, how long it waited (the hours blocked on a person), and the agent session paused on it,
  all in PostgreSQL.
