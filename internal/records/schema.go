// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	schemas "github.com/bitwise-media-group/ktiro/schemas/records"
)

// compiledSchemas are the record schemas, compiled once from the files
// embedded from schemas/records.
type compiledSchemas struct {
	intent, plan, interruption, gate, run, policy, deployment, evidence *jsonschema.Schema
	// defined is intent.schema.json#/$defs/defined: the fields an intent
	// must carry once it is defined.
	defined *jsonschema.Schema
}

// rawSchemas are the embedded schema files by $id.
var rawSchemas = map[string][]byte{
	schemas.IntentURL:       schemas.Intent,
	schemas.PlanURL:         schemas.Plan,
	schemas.InterruptionURL: schemas.Interruption,
	schemas.GateURL:         schemas.Gate,
	schemas.RunURL:          schemas.Run,
	schemas.PolicyURL:       schemas.Policy,
	schemas.DeploymentURL:   schemas.Deployment,
	schemas.EvidenceURL:     schemas.Evidence,
}

var recordSchemas = sync.OnceValues(func() (*compiledSchemas, error) {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	c.UseLoader(refuseLoader{})
	for url, raw := range rawSchemas {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("parse schema %s: %w", url, err)
		}
		if err := c.AddResource(url, doc); err != nil {
			return nil, err
		}
	}
	var s compiledSchemas
	var err error
	if s.intent, err = c.Compile(schemas.IntentURL); err != nil {
		return nil, err
	}
	if s.plan, err = c.Compile(schemas.PlanURL); err != nil {
		return nil, err
	}
	if s.interruption, err = c.Compile(schemas.InterruptionURL); err != nil {
		return nil, err
	}
	if s.gate, err = c.Compile(schemas.GateURL); err != nil {
		return nil, err
	}
	if s.run, err = c.Compile(schemas.RunURL); err != nil {
		return nil, err
	}
	if s.policy, err = c.Compile(schemas.PolicyURL); err != nil {
		return nil, err
	}
	if s.deployment, err = c.Compile(schemas.DeploymentURL); err != nil {
		return nil, err
	}
	if s.evidence, err = c.Compile(schemas.EvidenceURL); err != nil {
		return nil, err
	}
	if s.defined, err = c.Compile(schemas.IntentURL + "#/$defs/defined"); err != nil {
		return nil, err
	}
	return &s, nil
})

// mustSchemas returns the compiled schemas. The schemas are embedded and
// covered by tests, so a failure here is a build defect, not an input
// error.
func mustSchemas() *compiledSchemas {
	s, err := recordSchemas()
	if err != nil {
		panic(fmt.Sprintf("records: embedded schemas do not compile: %v", err))
	}
	return s
}

// refuseLoader is a jsonschema loader that loads nothing: the record
// schemas reference only themselves.
type refuseLoader struct{}

// Load refuses every URL.
func (refuseLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("schema reference %s is not resolved: only local references are allowed", url)
}

// validate checks the frontmatter against sch and reports each failing
// keyword on c at the line of the field it concerns. It reports whether the
// frontmatter is valid.
func validate(c *collector, f *frontmatter, sch *jsonschema.Schema) bool {
	err := sch.Validate(f.value)
	if err == nil {
		return true
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		c.errorf(1, "%v", err)
		return false
	}
	before := len(c.diags)
	report(c, f, ve)
	if len(c.diags) == before {
		c.errorf(1, "%v", err)
	}
	return false
}

// report walks a validation error tree, reporting each failure on c.
func report(c *collector, f *frontmatter, e *jsonschema.ValidationError) {
	loc := e.InstanceLocation
	at := func(extra ...string) []string { return append(slices.Clone(loc), extra...) }
	switch k := e.ErrorKind.(type) {
	case *kind.Schema, *kind.Group, *kind.Reference, *kind.AllOf:
		for _, cause := range e.Causes {
			report(c, f, cause)
		}
	case *kind.AnyOf, *kind.OneOf:
		// The alternatives' own failures read as contradictory demands
		// ("choices is missing", "other is missing"), so report them as
		// one finding.
		alts := make([]string, 0, len(e.Causes))
		for _, cause := range e.Causes {
			alts = append(alts, strings.Join(leafMessages(cause, len(loc)), ", "))
		}
		c.errorf(f.line(loc...), "%s: must satisfy one of: %s", nameOf(f, loc), strings.Join(alts, "; or "))
	case *kind.Not:
		c.errorf(f.line(loc...), "%s: %s", nameOf(f, loc), notMessage(e.SchemaURL))
	case *kind.AdditionalProperties:
		for _, p := range k.Properties {
			c.errorf(f.line(at(p)...), "%s: unknown field", fieldPath(at(p)))
		}
	case *kind.Required:
		for _, p := range k.Missing {
			c.errorf(f.line(loc...), "%s: required field is missing", fieldPath(at(p)))
		}
	case *kind.PropertyNames:
		// The record schemas use propertyNames only to keep each run phase
		// to its own blocks.
		msg := "not allowed here"
		if phase, ok := field(f.value, "phase").(string); ok && len(loc) == 0 {
			msg = "not allowed in a " + phase + " run, whose blocks are its phase's own"
		}
		c.errorf(f.line(at(k.Property)...), "%s: %s", fieldPath(at(k.Property)), msg)
	default:
		c.errorf(f.line(loc...), "%s: %s", nameOf(f, loc), kindMessage(k))
	}
}

// leafMessages flattens a failed alternative into its leaf messages, with
// field paths relative to the alternative's location, base tokens deep.
func leafMessages(e *jsonschema.ValidationError, base int) []string {
	if len(e.Causes) == 0 {
		rel := e.InstanceLocation[min(base, len(e.InstanceLocation)):]
		switch k := e.ErrorKind.(type) {
		case *kind.Required:
			return []string{withPath(rel, "needs "+strings.Join(k.Missing, ", "))}
		case *kind.Not:
			return []string{withPath(rel, notMessage(e.SchemaURL))}
		default:
			return []string{withPath(rel, kindMessage(k))}
		}
	}
	var out []string
	for _, cause := range e.Causes {
		out = append(out, leafMessages(cause, base)...)
	}
	return out
}

// kindMessage is the library's message for one failed keyword, without the
// instance location it would prefix.
func kindMessage(k jsonschema.ErrorKind) string {
	msg := (&jsonschema.ValidationError{ErrorKind: k}).Error()
	return strings.TrimPrefix(msg, "at '': ")
}

// withPath prefixes msg with the field path of loc, if any.
func withPath(loc []string, msg string) string {
	if p := fieldPath(loc); p != "" {
		return p + ": " + msg
	}
	return msg
}

// nameOf is the field path of loc, or what f calls the whole document
// for the root.
func nameOf(f *frontmatter, loc []string) string {
	if p := fieldPath(loc); p != "" {
		return p
	}
	return f.name
}

// notMessage explains a failed "not" keyword. The record schemas use "not"
// to forbid fields, as {"not": {"required": [a, b]}} (a and b are
// exclusive) or {"not": {"anyOf": [{"required": [a]}, ...]}} (none may be
// set); those forms get plain messages, and anything else names the keyword.
func notMessage(schemaURL string) string {
	not, _ := field(schemaAt(schemaURL), "not").(map[string]any)
	if names := requiredNames(not); len(names) == 1 {
		return names[0] + " must not be set"
	} else if len(names) == 2 {
		return strings.Join(names, " and ") + " cannot both be set"
	} else if len(names) > 2 {
		return strings.Join(names, ", ") + " cannot all be set"
	}
	if alts, ok := not["anyOf"].([]any); ok && len(not) == 1 {
		var names []string
		for _, alt := range alts {
			n := requiredNames(alt)
			if len(n) != 1 {
				names = nil
				break
			}
			names = append(names, n[0])
		}
		if len(names) > 0 {
			return strings.Join(names, " and ") + " must not be set"
		}
	}
	return "matches a schema it must not (" + schemaURL + "/not)"
}

// requiredNames returns the names of a schema of the form
// {"required": [...]}, or nil.
func requiredNames(sch any) []string {
	m, _ := sch.(map[string]any)
	req, ok := m["required"].([]any)
	if !ok || len(m) != 1 {
		return nil
	}
	names := make([]string, len(req))
	for i, r := range req {
		names[i] = fmt.Sprint(r)
	}
	return names
}

// schemaAt returns the raw schema object at an absolute schema location
// such as ".../interruption.schema.json#/allOf/1", or nil.
func schemaAt(loc string) any {
	url, frag, _ := strings.Cut(loc, "#")
	raw, ok := rawSchemas[url]
	if !ok {
		return nil
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	for _, tok := range pointerTokens(frag) {
		switch v := doc.(type) {
		case map[string]any:
			doc = v[tok]
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}
			doc = v[i]
		default:
			return nil
		}
	}
	return doc
}

// pointerTokens splits a JSON pointer into its unescaped tokens.
func pointerTokens(ptr string) []string {
	if ptr == "" {
		return nil
	}
	toks := strings.Split(strings.TrimPrefix(ptr, "/"), "/")
	for i, t := range toks {
		toks[i] = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
	}
	return toks
}
