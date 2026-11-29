---
name: ask-for-help
description:
  Raise an interruption, the record ktiro uses when an agent needs a person, and handle it until it is answered or
  withdrawn. Covers when to interrupt and when not to, how to shape the question with two to four options and at most
  one recommended, an honest confidence, follow-ups in the conversation rather than the record, revising options in
  place until answered, withdrawal, and never assuming an answer. Use when an agent reaches a decision branch it should
  not take alone, its confidence is low, it needs a clarification only a person can give, or a change implies a net-new
  ADR.
---

# Ask for help: raising an interruption

An **interruption** is an agent stopping the flow because it needs a person. ktiro records each one as
`hil/NNN-interruption.md` (`kind: Interruption`) in the intent's directory, and aims to need fewer of them over time. An
interruption costs a person's attention and holds the intent up, so every one should be worth it, and easy to answer.

You never write the file yourself. You raise the interruption through ktiro's tools (the `ktiro` MCP server). ktiro
assigns it to a person, commits it through its outbox, and resumes your Session with the answer. The transport lands in
M4; the record format is ktiro's `docs/records/interruption.md`.

## 1. First, try not to interrupt

Exhaust what you can determine yourself before you ask anyone:

- the repositories at their pinned commits: the code, its tests, its docs, its history;
- the intent's records: `intent.md`, `plan.md`, the earlier interruptions and gates in `hil/`, and the reports in
  `runs/`;
- the ADRs, the repository's own and the product-wide ones in the knowledge base;
- other intents that touched the same area.

If the answer is there, use it, and cite where you found it in your report. If a reasonable default exists and the
choice is cheap to reverse, take the default and record it as a deviation or a note instead of interrupting.

## 2. Raise it only for one of four triggers

| `trigger`         | When                                                                                      |
| ----------------- | ----------------------------------------------------------------------------------------- |
| `decision-branch` | Two or more viable paths lead to different outcomes, and the choice is not yours to make  |
| `low-confidence`  | You have a recommendation but cannot stand behind it; you must give your `confidence`     |
| `clarification`   | The records are ambiguous or contradictory, and only a person can say which reading holds |
| `new-adr`         | The change implies a net-new architecture decision; a person always agrees a new ADR      |

Gates are planned stops with their own record. Never raise an interruption to ask for approval a gate already gives.

## 3. Shape it so it is quick to answer

- **`header`**: a label of at most 12 characters, such as `Archive` or `Auth scope`.
- **`question`**: one question, ending in `?`. Not two questions joined by "and".
- **`options`**: two to four, with unique `label`s and a `description` each saying what follows from choosing it. Mark
  **at most one** `recommended: true`. A recommended option beats an open question: give your best answer and let the
  person confirm or overrule it. Add a `preview` (a snippet or a mock-up, with `previewLang`) when seeing the result
  decides faster than reading about it.
- **`confidence`**: required when the trigger is `low-confidence`. It is your honest confidence in your recommendation,
  from 0 to 1. Do not round it up to look decisive, or down to avoid owning the call.
- **`multiSelect`** only when several options can genuinely hold at once. Set **`allowOther: false`** only when a
  free-text answer could not be acted on.
- **Body**: an H1 equal to the header, then `## Context`: what you know, what you tried, where you looked, and why you
  cannot decide alone. Plain, visible text only, and no personal data.

## 4. While it is open

- **Never assume an answer.** Do not act on the option you recommended, and do not treat silence as consent. No answer
  is ever accepted by timeout. An interruption that waits too long is reassigned to the next suitable person. That is
  ktiro's concern, not yours.
- Keep working on anything that does not depend on the answer. If nothing can proceed, end your turn and say that you
  are waiting on the interruption.
- **Follow-ups happen in the conversation, not the record.** A person may ask back instead of answering. That back and
  forth is a conversation ktiro holds encrypted per subject, in PostgreSQL while it is live and then sealed to a
  compliance-hold archive. It never enters git. Reach it only through ktiro's tools, and reply plainly and briefly.
- **Revise the options in place.** If the conversation changes the choice, update `options` in the record (still two to
  four, at most one recommended, and `confidence` updated if it changed). Git history keeps the earlier revision, and
  the answer names labels from the current options. Once the interruption is answered or withdrawn, the record is
  immutable.
- **Never put personal data in the record.** Anything personal a person tells you belongs in the conversation.

## 5. When it resolves

- **Answered.** The `answer` names one or more of the current option labels, free text in `other`, or both, with an
  optional `note`. Act on exactly that. If the answer is free text you cannot act on, ask in the conversation; if a new
  decision is needed, raise a new interruption.
- **No longer needed.** If the question stops mattering, withdraw the interruption with a one-sentence `reason`: for
  example, you found the answer in an ADR, or a replan removed the slice. Never delete an interruption, and never
  withdraw one that has been answered.

Report every interruption you raised, and how it resolved, in the phase's `runs/` report.
