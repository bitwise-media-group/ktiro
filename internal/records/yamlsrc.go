// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"

	"go.yaml.in/yaml/v4"
)

// frontmatter is a record's decoded YAML frontmatter, keeping the node tree
// so a finding about a field can name the line it is on.
type frontmatter struct {
	// root is the top-level node, or nil when the frontmatter is empty.
	root *yaml.Node
	// offset is added to a node's frontmatter-relative line to make it a
	// file line: the frontmatter starts on file line 2.
	offset int
	// value is the frontmatter as plain JSON values, which the schema
	// validates and the typed structs are decoded from.
	value any
	// name is what messages call the whole document: "frontmatter", or
	// "record" for a pure YAML record.
	name string
}

// fileLine converts a frontmatter-relative line to a file line.
func (f *frontmatter) fileLine(n int) int {
	if n <= 0 {
		return 1
	}
	return n + f.offset
}

// decodeFrontmatter parses the frontmatter bytes, reporting YAML errors on
// c. It returns nil when the YAML does not parse.
func decodeFrontmatter(c *collector, front []byte) *frontmatter {
	return decodeYAML(c, front, 1, "frontmatter")
}

// decodeYAML parses one YAML document whose first line is file line
// offset+1, reporting YAML errors on c under name. It returns nil when the
// YAML does not parse.
func decodeYAML(c *collector, front []byte, offset int, name string) *frontmatter {
	f := &frontmatter{offset: offset, name: name}
	var doc yaml.Node
	if err := yaml.Unmarshal(front, &doc); err != nil {
		f.yamlError(c, err)
		return nil
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return f // an empty frontmatter: the schema reports it
	}
	f.root = doc.Content[0]
	literalTimestamps(f.root)
	var v any
	if err := f.root.Decode(&v); err != nil {
		f.yamlError(c, err)
		return nil
	}
	n, err := normalize(v)
	if err != nil {
		c.errorf(f.fileLine(f.root.Line), "%s: %v", f.name, err)
		return nil
	}
	f.value = n
	return f
}

// yamlError reports a YAML parse or construct error at the line it names.
func (f *frontmatter) yamlError(c *collector, err error) {
	var le *yaml.LoadError
	var les *yaml.LoadErrors
	switch {
	case errors.As(err, &les):
		for _, e := range les.Errors {
			c.errorf(f.fileLine(e.Mark.Line), "%s: %s", f.name, e.Message)
		}
	case errors.As(err, &le):
		c.errorf(f.fileLine(le.Mark.Line), "%s: %s", f.name, le.Message)
	default:
		c.errorf(1, "%s: %v", f.name, err)
	}
}

// literalTimestamps retags implicit timestamps as strings. JSON has no
// timestamp type, and a value such as `milestone: 2026-01-02` means the
// text, not a time to be reformatted.
func literalTimestamps(n *yaml.Node) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!timestamp" {
		n.Tag = "!!str"
	}
	for _, c := range n.Content {
		literalTimestamps(c)
	}
}

// normalize converts a decoded YAML value into plain JSON values: nil,
// bool, string, int64, uint64, float64, []any and map[string]any.
func normalize(v any) (any, error) {
	switch x := v.(type) {
	case nil, bool, string, int64, uint64:
		return x, nil
	case int:
		return int64(x), nil
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return nil, fmt.Errorf("%v is not a JSON number", x)
		}
		return x, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			n, err := normalize(e)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			n, err := normalize(e)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			ks, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("key %v is not a string", k)
			}
			n, err := normalize(e)
			if err != nil {
				return nil, err
			}
			out[ks] = n
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported value %v (%T)", v, v)
	}
}

// deref follows an alias to the node it names.
func deref(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// lookup finds the node at a JSON Schema instance location. It returns the
// mapping key for an object member (nil for the root and for sequence
// items) and the value node, either of which may be nil when the location
// is not in the tree.
func (f *frontmatter) lookup(loc []string) (key, value *yaml.Node) {
	value = deref(f.root)
	for _, tok := range loc {
		if value == nil {
			return nil, nil
		}
		switch value.Kind {
		case yaml.MappingNode:
			key = nil
			for i := 0; i+1 < len(value.Content); i += 2 {
				if value.Content[i].Value == tok {
					key = value.Content[i]
					value = deref(value.Content[i+1])
					break
				}
			}
			if key == nil {
				return nil, nil
			}
		case yaml.SequenceNode:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(value.Content) {
				return nil, nil
			}
			key, value = nil, deref(value.Content[i])
		default:
			return nil, nil
		}
	}
	return key, value
}

// line returns the file line of the field at loc: its key's line for an
// object member, the item's line for a sequence item, and the first line
// of the frontmatter for the root or a location not in the tree.
func (f *frontmatter) line(loc ...string) int {
	if len(loc) == 0 {
		return 1
	}
	key, value := f.lookup(loc)
	switch {
	case key != nil:
		return f.fileLine(key.Line)
	case value != nil:
		return f.fileLine(value.Line)
	default:
		return 1
	}
}

// fieldPath renders an instance location for a message: outcome[0].id.
func fieldPath(loc []string) string {
	var b bytes.Buffer
	for _, tok := range loc {
		if _, err := strconv.Atoi(tok); err == nil {
			b.WriteString("[" + tok + "]")
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(tok)
	}
	return b.String()
}
