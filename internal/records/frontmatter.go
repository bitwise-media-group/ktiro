// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"fmt"
)

// fence opens and closes a record's frontmatter.
const fence = "---"

// SplitError reports a record whose frontmatter fences are missing or
// malformed.
type SplitError struct {
	// Line is the 1-based line the problem was found on.
	Line int
	// Reason describes it.
	Reason string
}

// Error returns the reason with its line.
func (e *SplitError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Reason) }

// Split separates a record into its YAML frontmatter and its Markdown body.
//
// The file must open with a "---" line at byte 0. The frontmatter is every
// line up to the next "---" line, and the body is everything after that
// line, byte for byte. bodyLine is the 1-based line the body starts on, so
// a body-relative line n is file line bodyLine+n-1. Line endings are LF: a
// fence followed by CR is not a fence.
func Split(data []byte) (front, body []byte, bodyLine int, err error) {
	open, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok || string(open) != fence {
		return nil, nil, 0, &SplitError{Line: 1, Reason: "a record must start with a --- line opening its frontmatter"}
	}
	start := len(open) + 1
	line := 2
	for off := 0; off <= len(rest); {
		end := bytes.IndexByte(rest[off:], '\n')
		var l []byte
		next := len(rest) + 1
		if end >= 0 {
			l, next = rest[off:off+end], off+end+1
		} else {
			l = rest[off:]
		}
		if string(l) == fence {
			b := rest[min(next, len(rest)):]
			return data[start : start+off], b, line + 1, nil
		}
		if end < 0 {
			break
		}
		off = next
		line++
	}
	return nil, nil, 0, &SplitError{Line: 1, Reason: "the frontmatter opened here is never closed by a --- line"}
}
