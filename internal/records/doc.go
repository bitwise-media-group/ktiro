// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package records parses, validates and renders the records a tenant's
// intents repository keeps in git (ADR 0003): intents/<id>-<slug>/intent.md,
// plan.md, and hil/NNN-interruption.md and hil/NNN-gate.md.
//
// A record is YAML frontmatter between "---" fences at byte 0, then a
// Markdown body. [Parse] validates the frontmatter against the record kind's
// JSON Schema (draft 2020-12, embedded from schemas/records so validation
// runs against the published files), decodes it into a typed struct
// ([Intent], [Plan], [Interruption], [Gate]), and checks the body: the H1,
// the allowed H2 sections in order, and the plain, visible text rule.
// Findings are [Diagnostics] positioned at file lines, mapped from JSON
// Schema instance locations back through the YAML node tree.
//
// [Render] writes a record in canonical form, so Parse then Render is the
// identity on canonical files; the M5 outbox writer commits through it.
// [Lint] checks a whole repository: every file, then the rules across files
// (directory names, unique ids, references, plan coverage and slice graph,
// hil/ numbering and gate subjects), with errors that fail and warnings
// that do not. It also reads the repository's .ktiro/template.lock, when
// present, and warns about templates rendered from a local directory rather
// than a published version. [NextID], [Slugify] and [Scaffold] back `ktiro new intent`.
//
// The record types still in review (runs/<phase>.md, policy.md, the
// evidence manifest) slot in as further Record implementations: a schema in
// schemas/records, a struct, a check function in record.go's dispatch, and
// their file pattern in lint.go, which today accepts those files unvalidated.
package records
