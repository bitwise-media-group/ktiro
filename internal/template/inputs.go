// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"unicode"
	"unicode/utf8"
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
