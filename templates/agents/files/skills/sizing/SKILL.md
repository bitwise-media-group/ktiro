---
name: sizing
description:
  Size a ktiro intent in agent turns and contextFit, the share of one orchestrator context window it needs, and split
  anything too big for one orchestrator into intents linked by dependsOn. Use when a definer sets an intent's sizing, a
  request spans many repositories or outcomes, an outcome rubric grows past six to eight items, or past intents ran well
  over their estimates.
---

# Sizing

An intent must be small enough for one orchestrator to own end to end in a single context window, with any number of
sub-agents. `sizing` is your estimate of whether it is:

```yaml
sizing: { turns: 140, contextFit: 0.55 }
```

- **`turns`**: the agent turns the whole intent needs, across every phase and sub-agent. It is a whole number of at
  least 1.
- **`contextFit`**: the share of one orchestrator context window the intent needs at its peak. It is greater than 0 and
  at most 1. The peak is usually engineering, when the orchestrator holds the rubric, the plan, and every slice's
  report.

## Estimating

Start from what drives size:

- the number of repositories, and of slices per repository the change will likely need;
- the number of outcome items, and how many need new tests, benchmarks or docs;
- unfamiliar code: no tests, no docs, or no ADRs to lean on;
- a migration, because expand and contract means more than one merge.

Then compare with shipped intents of the same shape. Their `runs/` reports record estimated and measured usage. Rough
anchors: a one-repository change with two or three outcomes is about 60 turns; a two-repository change with a migration
is about 150; anything near 300 is usually two intents.

## When to split

Split when `contextFit` is above about 0.7, when `turns` is above about 300, or when the rubric has more than eight
items. Split along seams that each deliver value on their own:

- by outcome: each new intent takes a subset of the outcomes that stands alone;
- by layer, when one part is a prerequisite: the API or the migration first, then its consumers. The later intent
  `dependsOn` the earlier one;
- never into intents that are only useful together, unless the first ships dark behind a flag.

Propose the split rather than making it: the person who asked owns the request. Raise a `decision-branch` interruption
(the `ask-for-help` skill) with the split you recommend as one option and keeping the intent whole as another, and give
the sizing of each. Only after the answer do you write the new intents, each with its own rubric and `dependsOn`.
