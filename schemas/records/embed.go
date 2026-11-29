// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package records embeds the published JSON Schemas for the records a
// tenant's intents repository keeps (intent.md, plan.md,
// hil/NNN-interruption.md and hil/NNN-gate.md so far), so internal/records
// validates against the same files the repository publishes rather than a
// copy that could drift. The record types still in review (runs/,
// policy.md, the evidence manifest) join here as they are approved.
package records

import _ "embed"

// Intent is the JSON Schema for the frontmatter of intents/<id>-<slug>/intent.md.
//
//go:embed intent.schema.json
var Intent []byte

// Plan is the JSON Schema for the frontmatter of intents/<id>-<slug>/plan.md.
//
//go:embed plan.schema.json
var Plan []byte

// Interruption is the JSON Schema for the frontmatter of
// intents/<id>-<slug>/hil/NNN-interruption.md.
//
//go:embed interruption.schema.json
var Interruption []byte

// Gate is the JSON Schema for the frontmatter of
// intents/<id>-<slug>/hil/NNN-gate.md.
//
//go:embed gate.schema.json
var Gate []byte

// IntentURL, PlanURL, InterruptionURL and GateURL are the schemas' $id
// values.
const (
	IntentURL       = "https://github.com/bitwise-media-group/ktiro/schemas/records/intent.schema.json"
	PlanURL         = "https://github.com/bitwise-media-group/ktiro/schemas/records/plan.schema.json"
	InterruptionURL = "https://github.com/bitwise-media-group/ktiro/schemas/records/interruption.schema.json"
	GateURL         = "https://github.com/bitwise-media-group/ktiro/schemas/records/gate.schema.json"
)
