// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Render writes rec in canonical form: "---", the frontmatter, "---", then
// the body byte for byte; or, for a pure YAML record ([*Deployment],
// [*Evidence]), the YAML alone.
//
// The canonical frontmatter has its keys in schema order (the structs'
// field order), block style throughout with two-space indentation and
// sequences indented under their key, empty lists as [], strings plain
// where YAML allows and double-quoted where it does not (so ids are "0128"),
// multi-line strings as literal blocks, no line wrapping, integral numbers
// without a fraction and others in plain decimal. Comments, anchors and
// flow style in the input are not kept. Parse then Render is the identity on
// a canonical file; Render then Parse returns the record it was given.
func Render(rec Record) ([]byte, error) {
	v := reflect.ValueOf(rec)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return nil, fmt.Errorf("render: nil record")
	}
	root, err := encodeNode(v)
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", rec.RecordKind(), err)
	}
	front, err := yaml.Dump(root, yaml.WithIndent(2), yaml.WithCompactSeqIndent(false), yaml.WithLineWidth(-1),
		yaml.WithQuotePreference(yaml.QuoteDouble), yaml.WithUnicode(true))
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", rec.RecordKind(), err)
	}
	if _, ok := rec.(interface{ pureYAML() }); ok {
		return front, nil
	}
	var b bytes.Buffer
	b.WriteString(fence + "\n")
	b.Write(front)
	b.WriteString(fence + "\n")
	b.Write(rec.BodyBytes())
	return b.Bytes(), nil
}

// encodeNode encodes a record value as a YAML node, by the rules Render
// documents.
func encodeNode(v reflect.Value) (*yaml.Node, error) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
		}
		return encodeNode(v.Elem())
	case reflect.Struct:
		return encodeStruct(v)
	case reflect.Slice:
		n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		if v.Len() == 0 {
			n.Style = yaml.FlowStyle
		}
		for i := range v.Len() {
			item, err := encodeNode(v.Index(i))
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, item)
		}
		return n, nil
	case reflect.Map:
		return encodeMap(v)
	case reflect.String:
		n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v.String()}
		switch {
		case strings.Contains(n.Value, "\n"):
			n.Style = yaml.LiteralStyle
		case yaml11Ambiguous.MatchString(n.Value):
			n.Style = yaml.DoubleQuotedStyle
		}
		return n, nil
	case reflect.Bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v.Bool())}, nil
	case reflect.Int, reflect.Int64, reflect.Uint64:
		if v.Kind() == reflect.Uint64 {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatUint(v.Uint(), 10)}, nil
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(v.Int(), 10)}, nil
	case reflect.Float64:
		return encodeFloat(v.Float())
	default:
		return nil, fmt.Errorf("unsupported field type %s", v.Type())
	}
}

// encodeStruct encodes a struct as a mapping of its yaml-tagged fields, in
// field order. An omitempty field is left out when it is a nil pointer, a
// nil slice or an empty string; a non-nil empty slice is kept as [], since
// the schema distinguishes an empty list from an absent one.
func encodeStruct(v reflect.Value) (*yaml.Node, error) {
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	t := v.Type()
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("yaml")
		if !sf.IsExported() || tag == "-" || tag == "" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		fv := v.Field(i)
		if opts == "omitempty" && omitted(fv) {
			continue
		}
		val, err := encodeNode(fv)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name}, val)
	}
	if len(n.Content) == 0 {
		n.Style = yaml.FlowStyle
	}
	return n, nil
}

// omitted reports whether an omitempty field is absent.
func omitted(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Interface, reflect.Map:
		return v.IsNil()
	case reflect.String:
		return v.Len() == 0
	}
	return false
}

// yaml11Ambiguous matches strings that YAML 1.2 reads as strings but YAML
// 1.1 readers (still common in Markdown tooling) read as booleans or
// sexagesimal numbers. Render quotes them so every reader sees a string.
var yaml11Ambiguous = regexp.MustCompile(`^(?:[yYnN]|[yY]es|YES|[nN]o|NO|[oO]n|ON|[oO]ff|OFF|` +
	`[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?)$`)

// maxExactInt is the largest integer a float64 holds exactly.
const maxExactInt = 1 << 53

// encodeFloat writes an integral number as an integer and any other in
// plain decimal, so 42000 stays 42000 rather than 4.2e+04.
func encodeFloat(f float64) (*yaml.Node, error) {
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		return nil, fmt.Errorf("%v is not a JSON number", f)
	case f == math.Trunc(f) && math.Abs(f) < maxExactInt:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(f), 10)}, nil
	case math.Abs(f) >= maxExactInt:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(f, 'e', -1, 64)}, nil
	default:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(f, 'f', -1, 64)}, nil
	}
}

// encodeMap encodes a string-keyed map as a mapping in key order.
func encodeMap(v reflect.Value) (*yaml.Node, error) {
	if v.Type().Key().Kind() != reflect.String {
		return nil, fmt.Errorf("unsupported map key type %s", v.Type().Key())
	}
	keys := v.MapKeys()
	slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
	n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if len(keys) == 0 {
		n.Style = yaml.FlowStyle
	}
	for _, k := range keys {
		val, err := encodeNode(v.MapIndex(k))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k.String(), err)
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k.String()}, val)
	}
	return n, nil
}
