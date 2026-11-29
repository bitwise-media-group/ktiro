// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"fmt"
	"io"
	"strings"
)

// unifiedContext is the number of unchanged lines around each hunk.
const unifiedContext = 3

// writeUnified writes the hunks of a unified diff from a to b, without file
// headers. It writes nothing when they are equal.
func writeUnified(w io.Writer, a, b string) error {
	la, lb := splitLines(a), splitLines(b)
	script := editScript(matchLines(la, lb), len(la), len(lb))
	for i := 0; i < len(script); {
		for i < len(script) && script[i].kind == editEqual {
			i++
		}
		if i == len(script) {
			break
		}
		start := max(i-unifiedContext, 0)
		// Extend the hunk across changes separated by at most twice the
		// context, as diff -u does.
		end := i
		for end < len(script) {
			if script[end].kind != editEqual {
				end++
				continue
			}
			run := end
			for run < len(script) && script[run].kind == editEqual {
				run++
			}
			if run == len(script) || run-end > 2*unifiedContext {
				break
			}
			end = run
		}
		end = min(end+unifiedContext, len(script))
		if err := writeHunk(w, script[start:end], la, lb); err != nil {
			return err
		}
		i = end
	}
	return nil
}

// writeHunk writes one hunk: its header, then its lines.
func writeHunk(w io.Writer, hunk []edit, la, lb []string) error {
	var na, nb int
	for _, e := range hunk {
		if e.kind != editInsert {
			na++
		}
		if e.kind != editDelete {
			nb++
		}
	}
	// A side with no lines in the hunk is numbered by the line before it.
	sa, sb := hunk[0].a, hunk[0].b
	if na > 0 {
		sa++
	}
	if nb > 0 {
		sb++
	}
	var buf strings.Builder
	fmt.Fprintf(&buf, "@@ -%s +%s @@\n", hunkRange(sa, na), hunkRange(sb, nb))
	for _, e := range hunk {
		var line string
		prefix := byte(e.kind)
		switch e.kind {
		case editInsert:
			line = lb[e.b]
		case editDelete:
			line = la[e.a]
		default:
			line, prefix = la[e.a], ' '
		}
		buf.WriteByte(prefix)
		buf.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			buf.WriteString("\n\\ No newline at end of file\n")
		}
	}
	_, err := io.WriteString(w, buf.String())
	return err
}

// hunkRange formats a hunk's start and length, omitting a length of one.
func hunkRange(start, n int) string {
	if n == 1 {
		return fmt.Sprint(start)
	}
	return fmt.Sprintf("%d,%d", start, n)
}
