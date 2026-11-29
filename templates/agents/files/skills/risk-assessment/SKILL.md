---
name: risk-assessment
description:
  Write the assessment in a ktiro plan.md, giving an honest, calibrated pSuccess, an impact of minimal, low, moderate or
  high, and a reason, knowing that the tenant's gate policy reads it to decide whether a person must approve the plan.
  Use when a planner assesses a plan, revises the assessment on replan, or is tempted to round pSuccess up to clear an
  auto-skip threshold.
---

# Risk assessment

```yaml
assessment:
  pSuccess: 0.86
  impact: low
  reason: One repository, no schema change, behind a flag.
```

The tenant's policy reads this claim to decide whether the `plan-approved` gate needs a person, for example
auto-skipping at `pSuccess` of at least 0.9 and `impact` of at most `low`. The claim removes a person from a decision
exactly when it says the decision is safe. An inflated assessment is the most expensive mistake a planner can make.

## pSuccess

The probability that the plan, as written, delivers every outcome without a replan: every slice lands, technical review
passes, and the outcomes grade as met. It is not the probability that the code compiles.

Start from the base rate of comparable shipped intents, whose `runs/` reports show which needed a replan. Then adjust:

- **Down** for each slice over about 80 turns, code without tests, a migration, a public API change, more than one
  repository, an `adrChanges` entry, an outcome checked only by `canary` or `human`, and anything the survey could not
  pin down.
- **Up** only for strong evidence: a near-identical shipped intent, a change fully covered by existing tests, a single
  slice.

State the number you believe. If it lands just under a policy threshold, leave it there. Do not round to the threshold.

## Impact

What happens if the change is wrong once it ships:

| `impact`   | If it is wrong                                                                                   |
| ---------- | ------------------------------------------------------------------------------------------------ |
| `minimal`  | Nothing a user notices: docs, internal tooling, dead-flag removal                                |
| `low`      | A contained, reversible defect behind a flag, or in a non-critical path                          |
| `moderate` | A visible defect for some users, or a change that is slow or awkward to reverse                  |
| `high`     | Data loss or corruption, a security exposure, money moving wrongly, or an irreversible migration |

A `security` or `data-integrity` intent is rarely below `moderate`. A schema migration without a contract step is never
below `moderate`.

## Reason

One sentence naming the facts that drove both numbers: repositories, migrations, flags, test coverage. A reviewer should
be able to disagree with it on the facts.

When you replan, assess from scratch. The previous revision's numbers are not an anchor.
