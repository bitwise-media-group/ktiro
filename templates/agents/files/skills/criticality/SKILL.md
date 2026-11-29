---
name: criticality
description:
  Classify a ktiro intent as security, data-integrity, feature or bug, with a one-sentence reason, knowing that agents
  set the classification, people set importance, and the kind orders the queue ahead of value. Use when a definer
  classifies a new intent, reclassifies one after learning more, decides whether a defect is a bug or a data-integrity
  issue, or a request mixes a security concern with a feature.
---

# Criticality

`classification` is set by agents, never by people. It orders the queue first, ahead of value and importance, so it must
follow the evidence, not the urgency of whoever asked.

```yaml
classification:
  kind: bug
  reason: Exports silently skip invoices dated on the last day of a range; no data is altered or exposed.
```

## The kinds, most critical first

| `kind`           | When                                                                                                             |
| ---------------- | ---------------------------------------------------------------------------------------------------------------- |
| `security`       | Confidentiality, integrity or availability is exposed to someone who should not have it, or a control is missing |
| `data-integrity` | Stored data is or can become wrong, lost, duplicated or out of reconciliation, without an attacker               |
| `feature`        | A new capability, or a deliberate change to existing behaviour                                                   |
| `bug`            | Existing behaviour does not match its specification or its docs, and no data is harmed                           |

## Deciding

- Classify by the **worst true reading** of the evidence, not the most likely one. If an export bug could leak another
  tenant's invoices, it is `security` until shown otherwise.
- A defect that corrupts or drops stored data is `data-integrity`, even when the trigger is a plain bug. A defect that
  only shows wrong output from correct data is a `bug`.
- An intent raised from a scanner finding starts as `security`. Reclassify it only with a reason that addresses the
  finding.
- When a request mixes kinds, the intent takes the most critical kind it contains. If the parts are separable, propose a
  split (the `sizing` skill).

## The reason

One sentence giving the evidence for the kind and, where it matters, why it is not the more critical kind: "No data is
altered or exposed" for a bug, or "No attacker is needed; the ledger drifts on retry" for data integrity.

## Importance is not yours

`importance` (`low`, `normal`, `high`) is a person's tiebreaker after criticality and value. Never set it, change it or
argue for it in the record. If you think the classification and a person's importance disagree, put the evidence in
`## Context`, and let them decide.
