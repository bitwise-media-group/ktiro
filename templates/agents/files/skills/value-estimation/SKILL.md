---
name: value-estimation
description:
  Estimate a ktiro intent's value in the tenant's single value metric, recording the amount in the metric's unit from
  policy.md, a basis someone can check, and an honest confidence, without inflating it. Use when a definer sets or
  revises an intent's value, the request names customers, revenue, risk or cost, or the value of a bug, security fix or
  internal improvement has to be expressed in the tenant's metric.
---

# Value estimation

Every tenant has exactly one value metric. It is measurable and never subjective, and `policy.md` declares its name, its
unit (for example `£/yr` of ARR impact), its definition and its source. An intent's `value` is your estimate in that
metric. ktiro orders work by criticality, then value, then a person's importance, so the estimate decides what waits.

```yaml
value: { amount: 42000, basis: Three churn-risk accounts asked for it, confidence: 0.6 }
```

## Amount

- In the metric's unit, as a plain non-negative number with no currency sign or suffix.
- Estimate what this intent changes, not the value of the whole feature area.
- **Zero is a valid answer.** Internal clean-ups, flag removals and most fast-path intents are worth 0 in a revenue
  metric. Do not invent value to move an intent up the queue: criticality and importance exist for that.
- Security and data-integrity intents protect value. Estimate what is at risk if the exposure is exploited or the data
  drifts, at the metric's definition of protected value, and say so in the basis.

## Basis

One or two sentences that someone else could check: where the number comes from and how you got it. "Three churn-risk
accounts (ARR £14k each) asked for it in the last quarter" is checkable. "Customers want this" is not. Name sources by
where they live (a record, a dashboard, the metric's source table), never by a person's name.

## Confidence

From 0 to 1: how likely the amount is within a factor of two of the truth.

| Confidence | Typical evidence                                                      |
| ---------- | --------------------------------------------------------------------- |
| 0.8 to 1   | measured: the metric's source shows it, or a contract states it       |
| 0.5 to 0.8 | derived from measured inputs with one assumption                      |
| 0.2 to 0.5 | an analogy to a past intent, or a request without numbers             |
| under 0.2  | a guess; raise an interruption instead if the value decides the order |

Calibrate against shipped intents: the operate phase measures the metric on the exposed cohort, so past estimates can be
checked. When the value would change the intent's place in the queue and your confidence is under 0.5, raise a
`low-confidence` interruption (the `ask-for-help` skill) with your estimate as the recommended option.
