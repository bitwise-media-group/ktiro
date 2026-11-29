# Policy

**Placeholder.** The schema of this file is item 6 of ktiro's M1 schema review and has not been agreed. Until it is,
this file has no frontmatter contract and nothing reads it. Do not add frontmatter yet: the agreed schema will replace
this text.

Once agreed, `policy.md` will hold the rules ktiro applies to every intent of this tenant:

- **The value metric.** Exactly one, measurable and never subjective: its name, its unit (for example `£/yr` of ARR
  impact), its definition and its source. Every intent's `value.amount` is in this unit.
- **Gate auto-skip rules.** The `pSuccess` floor and the impact ceiling under which a gate may be skipped, and the
  decisions that always need a person: business review of functional changes, net-new ADRs, changes to an existing ADR,
  and breaking changes.
- **WIP limits.** The most intents in flight in each phase, and the merge lane: how many intents merge at once.
- **The bug reserve.** The share of slots kept for bugs, so features never starve them.
- **Interruption reassignment.** How long an unanswered interruption waits before it moves to the next suitable person.
