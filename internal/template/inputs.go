// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// ErrInvalidInputs reports inputs that do not satisfy the template's
// inputs schema. The wrapped *jsonschema.ValidationError says where.
var ErrInvalidInputs = errors.New("inputs do not match the template's inputs schema")

// Inputs is an inputs document: a JSON object of plain values (nil, bool,
// string, int64, uint64, float64, []any, map[string]any).
type Inputs map[string]any

// ParseInputs parses a YAML or JSON inputs document. An empty document is
// an empty object.
func ParseInputs(data []byte) (Inputs, error) {
	v, err := decodeDocument(data)
	if err != nil {
		return nil, fmt.Errorf("inputs: %w", err)
	}
	if v == nil {
		return Inputs{}, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("inputs: want an object, got %T", v)
	}
	return Inputs(m), nil
}

// ReadInputs reads an inputs document from a YAML or JSON file.
func ReadInputs(path string) (Inputs, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	in, err := ParseInputs(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return in, nil
}

// Hash is "sha256:" and the hex sha256 of the inputs as canonical JSON
// (sorted keys, no insignificant whitespace, no HTML escaping).
func (in Inputs) Hash() (string, error) {
	data, err := in.canonical()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// canonical is the canonical JSON encoding of in; nil encodes as {}.
func (in Inputs) canonical() ([]byte, error) {
	if in == nil {
		in = Inputs{}
	}
	v, err := normalize(map[string]any(in))
	if err != nil {
		return nil, fmt.Errorf("inputs: %w", err)
	}
	return canonicalJSON(v)
}

// ValidateInputs checks in against the template's inputs schema.
func (t *Template) ValidateInputs(in Inputs) error {
	if in == nil {
		in = Inputs{}
	}
	v, err := normalize(map[string]any(in))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInputs, err)
	}
	if err := t.Manifest.inputs.Validate(v); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInputs, err)
	}
	return nil
}

// MergeInputs returns over deep-merged onto base: objects merge key by key,
// recursively, and any other value in over (a scalar, a list, null)
// replaces base's. Neither argument is modified.
func MergeInputs(base, over Inputs) Inputs {
	return Inputs(mergeObject(base, over))
}

// mergeObject merges two objects as MergeInputs does.
func mergeObject(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	maps.Copy(out, base)
	for k, v := range over {
		if vo, ok := asObject(v); ok {
			if bo, ok := asObject(out[k]); ok {
				out[k] = mergeObject(bo, vo)
				continue
			}
			out[k] = mergeObject(nil, vo) // a copy, so the result shares nothing with over
			continue
		}
		out[k] = v
	}
	return out
}

// asObject returns v as an object, whichever map type holds it.
func asObject(v any) (map[string]any, bool) {
	switch x := v.(type) {
	case map[string]any:
		return x, true
	case Inputs:
		return x, true
	}
	return nil, false
}

// InputProblems lists where err, an [ErrInvalidInputs], says the inputs
// fail their schema: one "<path>: <problem>" per failure, paths dotted
// from the document root (tenant.org), sorted. It returns nil when err
// carries no schema validation error.
func InputProblems(err error) []string {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	var out []string
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		if req, ok := e.ErrorKind.(*kind.Required); ok {
			for _, m := range req.Missing {
				out = append(out, inputPath(append(slices.Clone(e.InstanceLocation), m))+": missing")
			}
			return
		}
		msg := ""
		if u := e.BasicOutput(); u != nil && u.Error != nil {
			msg = u.Error.String()
		}
		out = append(out, inputPath(e.InstanceLocation)+": "+msg)
	}
	walk(ve)
	slices.Sort(out)
	return slices.Compact(out)
}

// inputPath dots an instance location; the root is "(inputs)".
func inputPath(loc []string) string {
	if len(loc) == 0 {
		return "(inputs)"
	}
	return strings.Join(loc, ".")
}

// exposed returns the inputs as templates see them: the first letter of
// every object key upper-cased, at every depth, so tenant.org reads as
// .Tenant.Org. Two keys that collide once upper-cased are an error.
func exposed(v any) (any, error) {
	switch x := v.(type) {
	case Inputs:
		return exposed(map[string]any(x))
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			ek := upperFirst(k)
			if _, dup := out[ek]; dup {
				return nil, fmt.Errorf("inputs: keys %q and another both read as .%s in templates", k, ek)
			}
			n, err := exposed(e)
			if err != nil {
				return nil, err
			}
			out[ek] = n
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			n, err := exposed(e)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	default:
		return v, nil
	}
}

// upperFirst upper-cases the first rune of s.
func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
