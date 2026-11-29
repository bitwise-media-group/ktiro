---
name: cost-budget
description:
  Keep one intent's Session inside its budget of turns and cost, using ktiro's measured usage rather than
  self-estimates, pacing sub-agent dispatches, and raising an interruption before the cap is reached. Use when an
  orchestrator plans dispatches, checks remaining budget, sees usage running ahead of the plan's estimates, or is warned
  that the Session's task will be cancelled at its cap.
---

# Cost and budget

Every Session has a budget. ktiro measures usage at its agentgateway, the only path to a model. That measurement covers
tokens, cache reads and writes, and cost per request, attributed to the Session's actor. When the cumulative cap is
reached, ktiro cancels the Session's task. Anything unfinished at that point is lost work. Your job is to finish inside
the budget, or to ask before you would not.

## Know the numbers

- **The estimate**: the intent's `sizing.turns`, and each slice's `turns` in `plan.md`.
- **The measurement**: ask ktiro's tools for the Session's usage so far and the remaining budget. Never estimate usage
  from your own transcript. The gateway's measurement is the one that is billed and the one `runs/` reports.

## Spend deliberately

- Give each sub-agent only what its task needs: the slice and the records it reads, not the whole history.
- Dispatch independent slices together. Parallel slices cost the same tokens as serial ones and finish sooner.
- Do not redo work. A sub-agent that failed on a fixable error gets the error and its own prior result, not a fresh
  start.
- Do not loop. If the same check fails twice for the same reason, stop and treat it as a finding: fix the cause, replan,
  or raise an interruption.

## When usage runs ahead

Compare measured usage with the estimate at each phase boundary and after each slice:

- **Within the estimate**: carry on.
- **Clearly over, with a known cause** (a slice was larger than predicted): record it in the phase report, and continue
  if the remaining budget covers the remaining slices at their estimates.
- **The remaining budget will not cover the remaining work**: stop dispatching and raise an interruption with the
  `decision-branch` trigger. Give options: for example raise the budget, split the intent, or drop a slice and replan.
  Recommend one. Never let the cap decide by cancelling you mid-change.

Record the estimate, the measured usage and the variance per phase in `runs/<phase>.md`, so that the definer's sizing
improves over time.
