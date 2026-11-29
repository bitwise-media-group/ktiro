---
name: intent-writing
description:
  Write or refine a ktiro intent.md exactly to its record format, with frontmatter per intent.schema.json, the H1 and
  Request body, the optional sections in order, the plain-text rule, subject ids instead of names, and what never goes
  in the file. Use when a definer scaffolds, defines or refines an intent, fixes an intent.md that ktiro lint refused,
  or converts a request into an intent record.
---

# Writing `intent.md`

`intent.md` lives at `intents/<id>-<slug>/intent.md` in the tenant's intents repository. Its frontmatter's contract is
ktiro's `schemas/records/intent.schema.json`, and `ktiro lint` checks the schema and the body rules below. The file is
close to write-once: it changes when someone edits the request or you refine the definition, never on a lifecycle
transition.

## Frontmatter

```yaml
---
apiVersion: ktiro.bitwisemedia.uk/v1alpha1
kind: Intent
id: "0128" # quoted; at least four digits; set by `ktiro new intent`
slug: invoice-zip-export # kebab-case; matches the directory; immutable once defined
title: Export a year of invoices as one ZIP # imperative, at most 100 characters
product: ktiro # one of the tenant's products
author: sub_01JDX3K9Q4T8V2M6N0P5R7S1WZ # a subject id, never a name or an email
contributors: [sub_01JDX4B2C6D8E0F3G5H7J9K1MN]
repositories: [bitwise-media-group/ktiro] # owner/name
dependsOn: ["0121"] # intent ids, quoted
milestone: M5
tags: [billing]
classification:
  kind: feature
  reason: New customer capability; no security or data-integrity exposure in the change.
importance: normal # set by a person; never by you
value: { amount: 42000, basis: Three churn-risk accounts asked for it, confidence: 0.6 }
sizing: { turns: 140, contextFit: 0.55 }
outcome:
  - id: O1
    text: A user can request a ZIP of every invoice in a date range from the portal.
    check: canary
  - id: O2
    text: Files inside the ZIP sort by invoice date.
    check: tests
---
```

- `id`, `slug`, `author` and `product` come from the scaffold. Do not change them.
- Once the `intent-accepted` gate is approved or auto-skipped, `repositories`, `classification`, `importance`, `value`,
  `sizing` and `outcome` are required. You write all of them except `importance`.
- `origin` appears only on agent-raised intents (`agent`, plus `finding` for a security intent). `fastPath` (`parent`,
  `reason`) marks an intent with no functional change. `closed` is a person's decision to stop. You never set it.
- No other fields. The schema rejects unknown keys.

## Body

```markdown
# Export a year of invoices as one ZIP

## Request

Why it matters, and what someone can do once it lands.

## Context

## Out of scope

## References
```

- An H1 exactly equal to `title`, then `## Request`.
- Optional sections, only in this order: `## Context`, `## Out of scope`, `## References`. Any other H2 fails lint.
- Questions are never a section. They are interruptions in `hil/` (the `ask-for-help` skill).
- References are permalinks pinned to a commit, never links to a moving branch.
- Keep the person's request in their words. Refine around it, and put what you learned in `## Context`.

## The plain-text rule

Plain, visible text only: no HTML comments, no `<details>`, no zero-width or other invisible characters, no raw HTML. A
gate approver reads every byte, and an agent reads bytes the approver may not see.

## Never in this file

- Names, emails or anything else personal. People appear only as subject ids, and you never invent one. Anything
  personal belongs in the conversation, which ktiro holds encrypted outside git.
- Phase, status, leases, queue positions, hours, cost, tokens, pull requests, check results or criterion pass/fail. All
  of that is derived or lives in PostgreSQL.
- The outcome's results. `runs/` grades outcome ids. `intent.md` only defines them.

Submit the file through ktiro's records tools. If `ktiro lint` refuses it, fix the record and resubmit it.
