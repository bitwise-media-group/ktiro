// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"encoding/json"
	"fmt"
	"sync"
	texttemplate "text/template"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"

	schemas "github.com/bitwise-media-group/ktiro/schemas/template"
)

// API identifiers shared by template.yaml and .ktiro/template.lock.
const (
	// APIVersion is the apiVersion of both documents.
	APIVersion = "ktiro.bitwisemedia.uk/v1alpha1"
	// KindTemplate is template.yaml's kind.
	KindTemplate = "Template"
	// KindTemplateLock is .ktiro/template.lock's kind.
	KindTemplateLock = "TemplateLock"
)

// Layout of a template tree.
const (
	// ManifestFile is the manifest at the template's root.
	ManifestFile = "template.yaml"
	// FilesDir holds the template's own files.
	FilesDir = "files"
	// BaselineDir holds the vendored baseline, when the manifest has one.
	BaselineDir = "baseline"
)

// Manifest is a parsed template.yaml. PROVISIONAL: its shape is settled in
// the M1 schema review, and schemas/template/template.schema.json is the
// contract; keep the two in step.
type Manifest struct {
	// APIVersion is always [APIVersion].
	APIVersion string `json:"apiVersion"`
	// Kind is always [KindTemplate].
	Kind string `json:"kind"`
	// Metadata names and describes the template.
	Metadata Metadata `json:"metadata"`
	// Inputs is the JSON Schema the inputs document must satisfy. Nil
	// accepts any object.
	Inputs map[string]any `json:"inputs,omitempty"`
	// Baseline says where baseline/ is vendored from. Nil means the
	// template has no baseline.
	Baseline *Baseline `json:"baseline,omitempty"`
	// Rewrites are applied to the baseline's text files.
	Rewrites []Rewrite `json:"rewrites,omitempty"`
	// Render is the glob allowlist, relative to files/, of the files that
	// go through text/template.
	Render []string `json:"render,omitempty"`
	// BuildSystem is set by workflows templates only, e.g. github-actions.
	BuildSystem string `json:"buildSystem,omitempty"`

	inputs *jsonschema.Schema // compiled Inputs
}

// Metadata names and describes a template.
type Metadata struct {
	// Name keys the template in the lock and names its OCI repository.
	Name string `json:"name"`
	// Description is a one-line summary.
	Description string `json:"description,omitempty"`
	// Version is optional; a published artifact's tag takes precedence.
	Version string `json:"version,omitempty"`
}

// Baseline is the upstream repository baseline/ is vendored from.
type Baseline struct {
	// Git is the repository's https URL.
	Git string `json:"git"`
	// Ref is the tag or commit vendored.
	Ref string `json:"ref"`
}

// Rewrite replaces From with To, rendered against the inputs, in the
// baseline's text files.
type Rewrite struct {
	// From is the literal text to replace.
	From string `json:"from"`
	// To is a template rendered against the inputs.
	To string `json:"to"`
}

// manifestSchema is the compiled schemas/template/template.schema.json.
var manifestSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compileEmbedded(schemas.ManifestURL, schemas.Manifest)
})

// ParseManifest parses and validates a template.yaml: against the published
// schema, then the parts a schema cannot check (the inputs schema compiles,
// the render globs and rewrite templates parse).
func ParseManifest(data []byte) (*Manifest, error) {
	raw, err := decodeDocument(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	sch, err := manifestSchema()
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(raw); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	js, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	var m Manifest
	if err := json.Unmarshal(js, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	// Keep the normalised value rather than encoding/json's float64s.
	if in, ok := raw.(map[string]any)["inputs"].(map[string]any); ok {
		m.Inputs = in
	}
	if err := m.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	return &m, nil
}

// check validates what the JSON Schema cannot, and compiles the inputs
// schema.
func (m *Manifest) check() error {
	inputs := m.Inputs
	if inputs == nil {
		inputs = map[string]any{"type": "object"}
	}
	sch, err := compileSchema("ktiro:template/"+m.Metadata.Name+"/inputs.json", inputs)
	if err != nil {
		return fmt.Errorf("inputs: %w", err)
	}
	m.inputs = sch
	for _, p := range m.Render {
		if !doublestar.ValidatePattern(p) {
			return fmt.Errorf("render: invalid glob %q", p)
		}
	}
	for i, rw := range m.Rewrites {
		if _, err := newTextTemplate(fmt.Sprintf("rewrites[%d].to", i)).Parse(rw.To); err != nil {
			return fmt.Errorf("rewrites[%d].to: %w", i, err)
		}
	}
	return nil
}

// renders reports whether the files/-relative path matches the render
// allowlist.
func (m *Manifest) renders(rel string) bool {
	for _, p := range m.Render {
		if doublestar.MatchUnvalidated(p, rel) {
			return true
		}
	}
	return false
}

// newTextTemplate returns an empty template with ktiro's FuncMap and strict
// missing-key handling.
func newTextTemplate(name string) *texttemplate.Template {
	return texttemplate.New(name).Option("missingkey=error").Funcs(funcMap)
}
