// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// funcMap is everything a template can call beyond text/template's
// builtins. Every function is pure: none reads files, the environment, the
// clock or the network, so a template renders the same bytes for the same
// inputs on any machine, which three-way updates depend on. Argument order
// follows sprig, so the piped value comes last.
var funcMap = map[string]any{
	"lower":      strings.ToLower,
	"upper":      strings.ToUpper,
	"trim":       strings.TrimSpace,
	"trimPrefix": func(prefix, s string) string { return strings.TrimPrefix(s, prefix) },
	"trimSuffix": func(suffix, s string) string { return strings.TrimSuffix(s, suffix) },
	"replace":    func(old, replacement, s string) string { return strings.ReplaceAll(s, old, replacement) },
	"contains":   func(substr, s string) bool { return strings.Contains(s, substr) },
	"hasPrefix":  func(prefix, s string) bool { return strings.HasPrefix(s, prefix) },
	"hasSuffix":  func(suffix, s string) bool { return strings.HasSuffix(s, suffix) },
	"split":      func(sep, s string) []string { return strings.Split(s, sep) },
	"join":       join,
	"quote":      strconv.Quote,
	"indent":     indent,
	"default":    defaultValue,
	"hasKey":     func(m map[string]any, key string) bool { _, ok := m[key]; return ok },
	"toJson":     func(v any) (string, error) { b, err := canonicalJSON(v); return string(b), err },
}

// join joins a list of any element type with sep.
func join(sep string, list any) (string, error) {
	rv := reflect.ValueOf(list)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return "", fmt.Errorf("join: want a list, got %T", list)
	}
	parts := make([]string, rv.Len())
	for i := range parts {
		parts[i] = fmt.Sprint(rv.Index(i).Interface())
	}
	return strings.Join(parts, sep), nil
}

// indent prefixes every non-empty line of s with n spaces.
func indent(n int, s string) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = pad + l
		}
	}
	return strings.Join(lines, "\n")
}

// defaultValue returns v, or def when v is nil or its type's zero value
// (an empty string, list or object, false or 0).
func defaultValue(def, v any) any {
	if v == nil {
		return def
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map, reflect.Slice, reflect.Array, reflect.String:
		if rv.Len() == 0 {
			return def
		}
	default:
		if rv.IsZero() {
			return def
		}
	}
	return v
}
