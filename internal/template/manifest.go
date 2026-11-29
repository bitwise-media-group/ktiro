// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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

// DefaultRender is the render allowlist of a manifest that states none.
const DefaultRender = "**/*.tmpl"

// Manifest is a parsed template.yaml. schemas/template/template.schema.json
// is the contract, and docs/records/template.md documents it; keep the
// three in step.
type Manifest struct {
	// APIVersion is always [APIVersion].
	APIVersion string `json:"apiVersion"`
	// Kind is always [KindTemplate].
	Kind string `json:"kind"`
	// Metadata names and describes the template.
	Metadata Metadata `json:"metadata"`
	// Inputs is the JSON Schema the inputs document must satisfy. Its root
	// is closed (type: object, additionalProperties: false). Nil means the
	// template takes no inputs: only an empty document is accepted.
	Inputs map[string]any `json:"inputs,omitempty"`
	// Baseline says where baseline/ is vendored from. Nil means the
	// template has no baseline.
	Baseline *Baseline `json:"baseline,omitempty"`
	// Rewrites are applied to the baseline's text files.
	Rewrites []Rewrite `json:"rewrites,omitempty"`
	// Render is the glob allowlist, relative to files/, of the files that
	// go through text/template. [ParseManifest] sets it to [DefaultRender]
	// when template.yaml has no render; a render that is present, even [],
	// replaces the default rather than adding to it.
	Render []string `json:"render,omitempty"`
	// Requires names the templates a tenant must already have rendered,
	// each into a repository of its own, before this one; provisioning
	// orders onboarding by it. Rendering does not enforce it: a render into
	// one repository cannot see the others.
	Requires []string `json:"requires,omitempty"`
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
	// Exclude are doublestar globs, relative to the baseline's root, of the
	// files a tenant never receives: the build does not vendor them and a
	// render skips them.
	Exclude []string `json:"exclude,omitempty"`
}

// Excludes reports whether a tenant never receives the baseline-relative
// file path: it is under .ktiro/, or it matches b.Exclude. .ktiro/ is ktiro's
// own state for the baseline repository, such as the lock an adopted baseline
// records (adopted: true, the baseline's own inputs), which must not reach a
// tenant's render. A nil Baseline excludes nothing.
func (b *Baseline) Excludes(rel string) bool {
	if b == nil {
		return false
	}
	if rel == stateDir || strings.HasPrefix(rel, stateDir+"/") {
		return true
	}
	for _, p := range b.Exclude {
		if doublestar.MatchUnvalidated(p, rel) {
			return true
		}
	}
	return false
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

// errOpenInputs reports an inputs schema whose root is not closed.
var errOpenInputs = errors.New("inputs: the schema's root must be closed, with type: object and " +
	"additionalProperties: false, so that an unknown or misspelt input is an error rather than ignored")

// ParseManifest parses and validates a template.yaml: against the published
// schema, then the parts a schema cannot check (the inputs schema compiles,
// the render and exclude globs and rewrite templates parse, requires does
// not name the template itself). A manifest without render gets
// [DefaultRender].
func ParseManifest(data []byte) (*Manifest, error) {
	raw, err := decodeDocument(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	// Ahead of the schema, which also requires it, for a clearer error.
	if doc, ok := raw.(map[string]any); ok {
		if in, ok := doc["inputs"].(map[string]any); ok && !closedObject(in) {
			return nil, fmt.Errorf("%s: %w", ManifestFile, errOpenInputs)
		}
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
	if m.Render == nil {
		m.Render = []string{DefaultRender}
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
		inputs = map[string]any{"type": "object", "additionalProperties": false}
	}
	if !closedObject(inputs) {
		return errOpenInputs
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
	if m.Baseline != nil {
		for _, p := range m.Baseline.Exclude {
			if !doublestar.ValidatePattern(p) {
				return fmt.Errorf("baseline.exclude: invalid glob %q", p)
			}
		}
	}
	if slices.Contains(m.Requires, m.Metadata.Name) {
		return fmt.Errorf("requires: %s names the template itself", m.Metadata.Name)
	}
	for i, rw := range m.Rewrites {
		if _, err := newTextTemplate(fmt.Sprintf("rewrites[%d].to", i)).Parse(rw.To); err != nil {
			return fmt.Errorf("rewrites[%d].to: %w", i, err)
		}
	}
	return nil
}

// closedObject reports whether a JSON Schema's root is a closed object.
func closedObject(sch map[string]any) bool {
	return sch["type"] == "object" && sch["additionalProperties"] == false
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
