// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package records embeds the published JSON Schemas for the records a
// tenant's intents repository keeps (intent.md, plan.md,
// hil/NNN-interruption.md, hil/NNN-gate.md, runs/<phase>.md,
// deployments/NNN-<environment>.yaml, evidence.yaml and policy.md), so
// internal/records validates against the same files the repository
// publishes rather than a copy that could drift.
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

// Run is the JSON Schema for the frontmatter of
// intents/<id>-<slug>/runs/<phase>.md.
//
//go:embed run.schema.json
var Run []byte

// Policy is the JSON Schema for the frontmatter of the intents repository's
// policy.md.
//
//go:embed policy.schema.json
var Policy []byte

// Deployment is the JSON Schema for intents/<id>-<slug>/deployments/NNN-<environment>.yaml.
//
//go:embed deployment.schema.json
var Deployment []byte

// Evidence is the JSON Schema for intents/<id>-<slug>/evidence.yaml.
//
//go:embed evidence.schema.json
var Evidence []byte

// The schemas' $id values.
const (
	IntentURL       = "https://github.com/bitwise-media-group/ktiro/schemas/records/intent.schema.json"
	PlanURL         = "https://github.com/bitwise-media-group/ktiro/schemas/records/plan.schema.json"
	InterruptionURL = "https://github.com/bitwise-media-group/ktiro/schemas/records/interruption.schema.json"
	GateURL         = "https://github.com/bitwise-media-group/ktiro/schemas/records/gate.schema.json"
	RunURL          = "https://github.com/bitwise-media-group/ktiro/schemas/records/run.schema.json"
	PolicyURL       = "https://github.com/bitwise-media-group/ktiro/schemas/records/policy.schema.json"
	DeploymentURL   = "https://github.com/bitwise-media-group/ktiro/schemas/records/deployment.schema.json"
	EvidenceURL     = "https://github.com/bitwise-media-group/ktiro/schemas/records/evidence.schema.json"
)
