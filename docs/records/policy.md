# `policy.md`

The tenant's rules for every intent, at the root of its intents repository. The controller reads it on every git sync,
and gates cite its skip rules by id. The frontmatter's contract is
[`schemas/records/policy.schema.json`](../../schemas/records/policy.schema.json).

## Example

This is bitwise-media-group's own policy for ktiro building ktiro.

```markdown
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Policy
tenant: bitwise-media-group
valueMetric:
  name: Engineering hours saved
  unit: h
  definition: >-
    Estimated hours an engineer would spend delivering the intent by hand, minus the person-hours ktiro actually
    consumed delivering it (answering interruptions, deciding gates, reviewing).
  source: >-
    The hand-built estimate is the definer's, made at definition and calibrated against comparable work; it is not
    measured. Person-hours consumed are measured by ktiro.
wip: { defining: 4, planning: 3, engineering: 4, technical: 3, business: 3, operate: 3 }
mergeLane: 1
bugReserve: 0.2
gates:
  intent-accepted:
    skip: []
  plan-approved:
    skip:
      - id: low-impact
        when: { pSuccessAtLeast: 0.9, impactAtMost: low }
  ready-for-review:
    skip:
      - id: checks-green
        when: { checksPassing: true }
  technically-sound:
    skip:
      - id: clean-review
        when: { verdictsPass: true, impactAtMost: low }
  results-accepted:
    skip:
      - id: no-functional-change
        when: { fastPath: true }
  outcome-confirmed:
    skip:
      - id: all-passing
        when: { outcomePassing: true, flagRemoved: true }
alwaysPerson: [net-new-adr, adr-change, breaking-change]
interruptions:
  reassignAfter: PT24H
---

# Policy

Every intent definition is accepted by a person while ktiro is dogfooding itself. The value metric is a per-intent
estimate, not an annual rate: most intents are one-off work.
```

## Fields

| Field           | Notes                                                                                                   |
| --------------- | ------------------------------------------------------------------------------------------------------- |
| `tenant`        | The Tenant's `spec.slug`                                                                                |
| `valueMetric`   | Exactly one; every intent's `value.amount` is in its `unit`. Say what is measured and what is estimated |
| `wip`           | The most intents in flight in each phase; fast-path intents ride alongside and take no slot             |
| `mergeLane`     | How many intents merge at once, across every repository they touch                                      |
| `bugReserve`    | The share of in-flight slots kept for bugs (0 to 0.5)                                                   |
| `gates`         | Every gate, with its named skip rules; `skip: []` means a person decides every time                     |
| `alwaysPerson`  | Changes a person always decides, whatever any skip rule says                                            |
| `interruptions` | `reassignAfter`: when an unanswered interruption or open gate moves to the next suitable person         |

## Skip rules

A rule's `when` is a conjunction over a fixed vocabulary, which ktiro computes from the gate's subject. There is no
expression language, so every rule can be read and linted.

| Condition         | True when                                                     | Evidence key     |
| ----------------- | ------------------------------------------------------------- | ---------------- |
| `pSuccessAtLeast` | the plan's `assessment.pSuccess` is at least the value        | `pSuccess`       |
| `impactAtMost`    | the plan's `assessment.impact` is at most the value           | `impact`         |
| `kinds`           | the intent's `classification.kind` is one of the values       | `kind`           |
| `fastPath`        | the intent has (or has not) a `fastPath`                      | `fastPath`       |
| `checksPassing`   | every pull request in the merge set has passing checks        | `checksPassing`  |
| `verdictsPass`    | `runs/technical.md` has `pass` from both review and security  | `verdictsPass`   |
| `outcomePassing`  | the latest graded run marks every outcome criterion `passing` | `outcomePassing` |
| `flagRemoved`     | the flag-removal fast-path intent has merged                  | `flagRemoved`    |

When a rule skips a gate, the gate records `decision.policy: <gate>/<rule>` and copies into `decision.evidence` the
values of exactly the conditions the rule read. `alwaysPerson` overrides every rule.

## Rules

- `tenant` matches the Tenant; skip rule ids are unique within each gate.
- A decided gate whose `decision.policy` names a rule no longer in this file is a warning, not an error: the gate
  records the evidence it was decided on, and policy may have changed since.
- Changing the policy is a commit by a person; branch protection on the intents repository decides who may make it.
- Pull order is not configurable: criticality, then value, then importance, then age.
- The body is free prose for people (an H1 `Policy`, then any sections), with the same plain-text rule as `intent.md`.
  Nothing reads it.

## Not here, and later

- **Conversation retention** is a Tenant setting, because it provisions a locked bucket
  ([ADR 0008](../adr/0008-hil-conversations-in-a-compliance-hold-archive.md)).
- **Product-level secondary metrics**, which never affect prioritisation but guard rollouts (each must improve, or slip
  by no more than a statistically significant margin, before a flag ramps), are planned. They will be an optional
  `products` map beside `valueMetric`, so adding them is not a breaking change.
- **Defining the metric during onboarding**, as a greenfield tenant's first intent, is planned.
