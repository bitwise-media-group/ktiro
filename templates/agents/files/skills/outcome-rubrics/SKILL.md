---
name: outcome-rubrics
description:
  Write the outcome rubric of a ktiro intent, the gradable list of what done means, with stable O ids that are never
  renumbered or reused and a check type per item (grader, tests, canary, benchmark or human). Use when a definer writes
  or refines an intent's outcome, splits a vague goal into gradable criteria, chooses how each criterion is checked, or
  edits a rubric that runs/ already grades.
---

# Outcome rubrics

The `outcome` list in `intent.md` is what done means. The planner covers each outcome id with slices, engineering
delivers them, the grader and reviewers grade them in `runs/`, and the canary measures some of them in production. A
rubric that cannot be graded cannot be passed, so write each item so that someone could decide pass or fail without
asking you.

## One item

```yaml
- id: O2
  text: Files inside the ZIP sort by invoice date.
  check: tests
```

- **`id`**: `O` followed by a number, unique within the intent.
- **`text`**: one observable statement in the present tense. Describe what a user, an operator or a system can do or
  see, not how it is built. "A user can request a ZIP of every invoice in a date range from the portal" is gradable.
  "Improve exports" is not.
- **`check`**: what grades it.

## Choosing the check

| `check`     | Use when                                                                        | Graded by                          |
| ----------- | ------------------------------------------------------------------------------- | ---------------------------------- |
| `tests`     | An automated test can assert it deterministically                               | the repository's test suite in CI  |
| `benchmark` | It is a performance bound: latency, throughput, memory                          | a benchmark against a stated bound |
| `canary`    | Only production behaviour shows it: adoption, error rate, a metric moving       | the canary against a control group |
| `grader`    | It is a judgement about the change itself: an API is consistent, a doc explains | the outcome grader in review       |
| `human`     | Only a person can judge it: a product or design call                            | a person in business review        |

Prefer the most mechanical check that is honest. A `tests` outcome needs a test that would fail without the change. Put
the bound in a `benchmark` outcome's text ("under 2 s for a year of invoices"). Use `human` sparingly: every `human`
outcome is a person's time.

## Stable ids

Runs grade outcomes by id, so ids are permanent:

- **Never renumber.** Removing `O2` leaves a gap. `O1, O3` is correct.
- **Never reuse.** A new item takes the next unused number, even when it replaces a removed one.
- **Never change an item's meaning under the same id.** A material change is a removal plus a new id. A wording fix that
  keeps the meaning may keep its id.

## A good rubric

- Two to six items for most intents. More than eight usually means the intent should split (the `sizing` skill).
- Each item stands alone, and together they cover the request. Nothing in `## Request` lacks an outcome.
- Nothing in the rubric is outside the request. Put such things in `## Out of scope` instead.
- For a bug, one item states the corrected behaviour, and a `tests` item proves it stays fixed.
- For a security intent, one item states the closed exposure in terms of the finding.

A change to the rubric of a defined intent goes back through the `intent-accepted` gate, and the plan's `intentDigest`
stops matching. Make the change only when the request needs it.
