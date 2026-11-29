---
name: adr-lookup
description:
  Find the architecture decision records an intent touches, in each target repository's docs/adr and the product-wide
  knowledge base, check the plan conforms to them, and propose a change to an existing ADR in plan.md adrChanges only
  against a high burden of proof, leaving net-new ADRs to technical review. Use when a planner surveys constraints for a
  plan, a design seems to conflict with an ADR, or deciding whether a change needs an ADR at all.
---

# ADR lookup

ADRs record decisions that every change must respect. They live in two places:

- **each repository's `docs/adr/`**, for decisions local to that repository;
- **the product knowledge base**, for product-wide decisions that span repositories.

## Finding the ones in play

1. List both places, and read each ADR's title and status. Superseded ADRs point at their successor: follow the chain
   and use the accepted one.
2. For each ADR whose scope overlaps the intent's paths, outcomes or repositories, read its Decision and Consequences.
3. Note the constraints each imposes on the plan, such as "runtime state goes to PostgreSQL, never to git", or "every
   change ships dark behind a flag".

Cite each ADR that shapes the plan in `## Approach`, by permalink pinned to the commit you read.

## Conforming

Plan within the ADRs. When a slice could be cut two ways and one conflicts with an ADR, choose the other. Reviewers
check conformance in technical review, and a non-conforming plan wastes the engineering phase.

## Changing an existing ADR

Propose a change only when the intent cannot be delivered within the ADR as written. The burden of proof is deliberately
high, and a person always decides. In `adrChanges`:

```yaml
adrChanges:
  - adr: bitwise-media-group/ktiro:docs/adr/0004-postgresql-runtime-state-minimal-crds.md
    summary: Allow the export job's progress in a CRD status, because the controller must resume it after a restart.
```

The `summary` states the change and why the ADR as written blocks the intent. In `## Approach`, show the alternatives
you tried within the ADR and why each fails. If the intent can proceed without the change, even at higher cost, plan it
that way and mention the ADR as a risk instead.

## Net-new ADRs are not yours

A decision no existing ADR covers is proposed in technical review, where the review agent drafts it and a person agrees
it. Do not add net-new ADRs to `adrChanges`. If the plan embodies such a decision, say so in `## Risks`, so that review
expects it.
