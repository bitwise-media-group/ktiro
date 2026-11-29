// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The plain, visible text rule: a gate approver reads every byte, and an
// agent reads bytes the approver may not see, so a record may hold nothing
// that renders invisibly. checkVisible applies the character rules to the
// whole file, frontmatter included (a title or an outcome is as much read
// by an agent as the body); checkPlainBody applies the Markdown rules (no
// HTML comments, no <details>) to the body.

// checkVisible reports invalid UTF-8 and invisible characters, one finding
// per offending line.
func checkVisible(c *collector, data []byte) {
	for n, line := range bytes.Split(data, []byte("\n")) {
		if !utf8.Valid(line) {
			c.errorf(n+1, "the line is not valid UTF-8")
			continue
		}
		var found []string
		seen := map[rune]bool{}
		for _, r := range string(line) {
			if invisible(r) && !seen[r] {
				seen[r] = true
				found = append(found, fmt.Sprintf("U+%04X", r))
			}
		}
		if len(found) > 0 {
			c.errorf(n+1, "invisible or bidirectional character %s: records hold plain, visible text only",
				strings.Join(found, ", "))
		}
	}
}

// invisible reports whether r renders as nothing, reorders text, or can
// smuggle data past a reader: control characters other than tab and line
// feed (so CR too), every format character (Unicode Cf: the zero-width
// characters U+200B to U+200F, the bidirectional embeddings, overrides and
// isolates U+202A to U+202E and U+2066 to U+2069, U+2060 to U+2064, U+FEFF,
// the soft hyphen, the tag characters U+E0000 to U+E007F, ...), variation
// selectors, the line and paragraph separators, and the blank-rendering
// fillers (U+034F, U+115F, U+1160, U+17B4, U+17B5, U+180E, U+2800, U+3164,
// U+FFA0).
func invisible(r rune) bool {
	switch r {
	case '\t', '\n':
		return false
	case 0x034F, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x180E, 0x2800, 0x3164, 0xFFA0:
		return true
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Variation_Selector, unicode.Zl, unicode.Zp)
}

var (
	htmlComment = regexp.MustCompile(`<!--`)
	detailsTag  = regexp.MustCompile(`(?i)</?details(?:[\s/>]|$)`)
)

// checkPlainBody reports HTML comments and <details> blocks in a body,
// outside fenced code and inline code spans, where they would display as
// text anyway.
func checkPlainBody(c *collector, lines []bodyLine) {
	for _, l := range lines {
		if l.code {
			continue
		}
		t := stripCodeSpans(l.text)
		if htmlComment.MatchString(t) {
			c.errorf(l.n, "an HTML comment: records hold plain, visible text only")
		}
		if detailsTag.MatchString(t) {
			c.errorf(l.n, "a <details> block: records hold plain, visible text only")
		}
	}
}

// stripCodeSpans removes inline code spans (a run of backticks up to the
// next run of the same length) from one line.
func stripCodeSpans(s string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		run := s[i : i+n]
		rest := s[i+n:]
		end := closingRun(rest, n)
		if end < 0 {
			// An unmatched run is literal backticks.
			b.WriteString(run)
			s = rest
			continue
		}
		s = rest[end+n:]
	}
}

// closingRun returns the index in s of the first run of exactly n
// backticks, or -1.
func closingRun(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		if j-i == n {
			return i
		}
		i = j
	}
	return -1
}
