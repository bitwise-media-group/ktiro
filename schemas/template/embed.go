// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package template embeds the published JSON Schemas for template.yaml and
// .ktiro/template.lock, so internal/template validates against the same
// files the repository publishes rather than a copy that could drift.
package template

import _ "embed"

// Manifest is the JSON Schema for a template's template.yaml.
//
//go:embed template.schema.json
var Manifest []byte

// Lock is the JSON Schema for a repository's .ktiro/template.lock.
//
//go:embed template-lock.schema.json
var Lock []byte

// ManifestURL and LockURL are the schemas' $id values.
const (
	ManifestURL = "https://github.com/bitwise-media-group/ktiro/schemas/template/template.schema.json"
	LockURL     = "https://github.com/bitwise-media-group/ktiro/schemas/template/template-lock.schema.json"
)
