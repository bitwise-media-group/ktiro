---
name: expand-contract-migrations
description:
  Make incompatible changes to databases, APIs, events and configuration in expand, migrate and contract steps that each
  deploy safely on their own, so old and new versions run side by side and every step can roll back. Use when an
  engineering agent renames or drops a column, table or field, changes an API or event shape, adds a NOT NULL
  constraint, changes a CRD schema, or plans a change that old and new code cannot both handle.
---

# Expand and contract

Deploys are not atomic. During a rollout, and for as long as a canary or a flag ramp lasts, old and new versions run
side by side against the same database, the same APIs and the same events. A change that breaks either version breaks
production. So an incompatible change becomes three compatible ones.

## The steps

1. **Expand.** Add the new shape next to the old: a nullable column, a new field, a new endpoint, a new event version.
   Old code ignores it. New code writes both shapes and still reads the old one.
2. **Migrate.** Backfill the new shape from the old in idempotent batches that can be safely resumed. Then switch reads
   to the new shape, behind the flag where there is one.
3. **Contract.** Once nothing reads or writes the old shape, and the flag is at 100% and removed, drop the old shape:
   the column, the field, the endpoint.

Each step is its own merge and its own deploy, and each must roll back cleanly to the step before. Expand and migrate
usually ship in the intent. Contract is usually a later fast-path intent, after the flag is gone. Tell the orchestrator
when your slice needs a step outside the plan.

## Databases

- Migrations are forward-only, run by the application under its migration lock, and use portable SQL. Never edit a
  migration that has shipped. Add a new one.
- Add columns nullable, or with a default that needs no table rewrite. Add `NOT NULL` only after a backfill, as its own
  migration.
- Build indexes without blocking writes where the database supports it.
- Never rename a column in place: expand to the new name, dual-write, migrate, contract.
- Row-level security and tenant scoping apply to new tables from their first migration.

## APIs, events and CRDs

- Add fields as optional, and never change a field's type or meaning in place.
- A new version of an endpoint or event sits beside the old one until every consumer has moved.
- For a CRD, add the field to the stored version as optional first. Removing it, or changing the stored version, is a
  contract step with its own conversion plan.

## In your report

List which step your slice is, what the next step is, and what must be true before it can run.
