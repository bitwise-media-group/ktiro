// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Severity says whether a finding fails lint.
type Severity int

const (
	// SeverityError fails lint and makes Parse return an error.
	SeverityError Severity = iota
	// SeverityWarning is reported but never fails: a stale plan, an unknown
	// file, an empty section.
	SeverityWarning
)

// String returns "error" or "warning".
func (s Severity) String() string {
	if s == SeverityWarning {
		return "warning"
	}
	return "error"
}

// MarshalText encodes the severity as its String.
func (s Severity) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText decodes "error" or "warning".
func (s *Severity) UnmarshalText(text []byte) error {
	switch string(text) {
	case "error":
		*s = SeverityError
	case "warning":
		*s = SeverityWarning
	default:
		return fmt.Errorf("unknown severity %q", text)
	}
	return nil
}

// Diagnostic is one finding about one file, positioned at a line where it
// can be.
type Diagnostic struct {
	// Path is the file the finding is about, slash-separated.
	Path string `json:"path"`
	// Line is the 1-based line in Path, or 0 when the finding is about the
	// file (or directory) as a whole.
	Line int `json:"line,omitempty"`
	// Severity says whether the finding fails lint.
	Severity Severity `json:"severity"`
	// Message describes the finding.
	Message string `json:"message"`
}

// String formats the diagnostic as `path:line: severity: message`, leaving
// out the line when it is unknown.
func (d Diagnostic) String() string {
	if d.Line > 0 {
		return fmt.Sprintf("%s:%d: %s: %s", d.Path, d.Line, d.Severity, d.Message)
	}
	return fmt.Sprintf("%s: %s: %s", d.Path, d.Severity, d.Message)
}

// Diagnostics is a list of findings. As an error it reports its errors; the
// warnings stay available to callers that range over it.
type Diagnostics []Diagnostic

// Error lists the diagnostics one per line.
func (ds Diagnostics) Error() string {
	lines := make([]string, len(ds))
	for i, d := range ds {
		lines[i] = d.String()
	}
	return strings.Join(lines, "\n")
}

// Errors returns the error-severity diagnostics.
func (ds Diagnostics) Errors() Diagnostics { return ds.only(SeverityError) }

// Warnings returns the warning-severity diagnostics.
func (ds Diagnostics) Warnings() Diagnostics { return ds.only(SeverityWarning) }

// HasErrors reports whether any diagnostic is an error.
func (ds Diagnostics) HasErrors() bool {
	return slices.ContainsFunc(ds, func(d Diagnostic) bool { return d.Severity == SeverityError })
}

func (ds Diagnostics) only(s Severity) Diagnostics {
	var out Diagnostics
	for _, d := range ds {
		if d.Severity == s {
			out = append(out, d)
		}
	}
	return out
}

// Sort orders the diagnostics by path, line, severity and message, and drops
// exact duplicates, so output is stable however the checks ran.
func (ds *Diagnostics) Sort() {
	slices.SortStableFunc(*ds, func(a, b Diagnostic) int {
		return cmp.Or(
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Severity, b.Severity),
			cmp.Compare(a.Message, b.Message),
		)
	})
	*ds = slices.Compact(*ds)
}

// WriteText writes one `path:line: severity: message` line per diagnostic.
func (ds Diagnostics) WriteText(w io.Writer) error {
	for _, d := range ds {
		if _, err := fmt.Fprintln(w, d.String()); err != nil {
			return err
		}
	}
	return nil
}

// Report is the machine-readable form of a lint run.
type Report struct {
	// Errors and Warnings count the diagnostics by severity.
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	// Diagnostics are the findings, sorted.
	Diagnostics Diagnostics `json:"diagnostics"`
}

// WriteJSON writes the diagnostics as an indented [Report].
func (ds Diagnostics) WriteJSON(w io.Writer) error {
	r := Report{Errors: len(ds.Errors()), Warnings: len(ds.Warnings()), Diagnostics: ds}
	if r.Diagnostics == nil {
		r.Diagnostics = Diagnostics{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

// collector accumulates diagnostics for one file.
type collector struct {
	path  string
	diags Diagnostics
}

func (c *collector) errorf(line int, format string, args ...any) {
	c.diags = append(c.diags, Diagnostic{Path: c.path, Line: line, Severity: SeverityError,
		Message: fmt.Sprintf(format, args...)})
}

func (c *collector) warnf(line int, format string, args ...any) {
	c.diags = append(c.diags, Diagnostic{Path: c.path, Line: line, Severity: SeverityWarning,
		Message: fmt.Sprintf(format, args...)})
}
