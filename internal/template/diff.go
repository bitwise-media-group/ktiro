// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import "strings"

// This file is a line diff: Myers' O((N+M)D) algorithm in its linear-space
// form ("An O(ND) Difference Algorithm and Its Variations", 1986, section
// 4b), bisecting where the forward and reverse searches meet, in the bounded
// style of diff-match-patch. It is small enough to own, it is what
// the three-way merge and the unified diff both build on, and no small,
// maintained module offers a line LCS that a diff3 can sit on.

// splitLines splits s into lines, each keeping its "\n". A final line
// without one is kept as it is, so joining the lines gives s back.
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// matchLines aligns a with b along a longest common subsequence. It returns,
// for every index of a, the index of the b line it is matched with, or -1.
// Matched indices increase strictly.
func matchLines(a, b []string) []int {
	ids := make(map[string]int)
	intern := func(lines []string) []int {
		out := make([]int, len(lines))
		for i, l := range lines {
			id, ok := ids[l]
			if !ok {
				id = len(ids)
				ids[l] = id
			}
			out[i] = id
		}
		return out
	}
	d := &differ{a: intern(a), b: intern(b), match: make([]int, len(a))}
	for i := range d.match {
		d.match[i] = -1
	}
	d.compare(0, len(a), 0, len(b))
	return d.match
}

// differ holds the state of one matchLines call.
type differ struct {
	a, b  []int // interned lines
	match []int // result: a index -> b index or -1
}

// compare matches a[a0:a1] against b[b0:b1].
func (d *differ) compare(a0, a1, b0, b1 int) {
	for a0 < a1 && b0 < b1 && d.a[a0] == d.b[b0] {
		d.match[a0] = b0
		a0, b0 = a0+1, b0+1
	}
	for a0 < a1 && b0 < b1 && d.a[a1-1] == d.b[b1-1] {
		a1, b1 = a1-1, b1-1
		d.match[a1] = b1
	}
	if a0 == a1 || b0 == b1 {
		return // the rest is pure insertion or deletion
	}
	x, y, ok := d.bisect(a0, a1, b0, b1)
	if !ok {
		return // unreachable; leaving the range unmatched is still a valid diff
	}
	d.compare(a0, x, b0, y)
	d.compare(x, a1, y, b1)
}

// maxDiffLines bounds the ranges bisect searches, so its O(n+m) buffers stay
// small. Template files are nowhere near it; beyond it two files are merged as
// if they shared no line.
const maxDiffLines = 1 << 20

// bisect finds where the forward and reverse searches for a shortest edit
// script between a[a0:a1] and b[b0:b1] meet, and returns that point. Both
// ranges are non-empty and differ in their first and last lines, so the
// edit distance is at least 2 and the point is never a corner: each half
// needs strictly fewer edits than the whole, and compare terminates. It
// fails only when the ranges share no line at all.
func (d *differ) bisect(a0, a1, b0, b1 int) (x, y int, ok bool) {
	n, m := a1-a0, b1-b0
	if n > maxDiffLines || m > maxDiffLines {
		return 0, 0, false // too large to search; compare leaves the range unmatched, still a valid diff
	}
	limit := (n + m + 1) / 2
	s := &bisection{d: d, a0: a0, a1: a1, b0: b0, b1: b1, n: n, m: m, delta: n - m, offset: limit,
		vf: make([]int, 2*limit+2), vb: make([]int, 2*limit+2)}
	for i := range s.vf {
		s.vf[i], s.vb[i] = -1, -1
	}
	s.vf[s.offset+1], s.vb[s.offset+1] = 0, 0
	for e := range limit {
		if x, y, ok := s.forward(e); ok {
			return x, y, true
		}
		if x, y, ok := s.reverse(e); ok {
			return x, y, true
		}
	}
	return 0, 0, false
}

// bisection is the state of one bisect: the furthest-reaching x on each
// diagonal k = x - y, forward from the start and in reverse from the end.
// Diagonals whose paths leave the grid are dropped from the search, as in
// diff-match-patch, so an overshooting path never reports a false overlap.
type bisection struct {
	d                          *differ
	a0, a1, b0, b1             int
	n, m, delta, offset        int
	vf, vb                     []int
	fStart, fEnd, bStart, bEnd int // diagonals dropped at each end
}

// step extends the path on diagonal k of v by one edit and the snake after
// it, comparing lines with eq. It returns the path's end.
func step(v []int, i, k, e int, n, m int, eq func(x, y int) bool) (x, y int) {
	if k == -e || (k != e && v[i-1] < v[i+1]) {
		x = v[i+1] // down: an insertion
	} else {
		x = v[i-1] + 1 // right: a deletion
	}
	y = x - k
	for x < n && y < m && eq(x, y) {
		x, y = x+1, y+1
	}
	v[i] = x
	return x, y
}

// forward runs edit e of the forward search. With an odd delta the paths
// meet on a forward step.
func (s *bisection) forward(e int) (x, y int, ok bool) {
	eq := func(x, y int) bool { return s.d.a[s.a0+x] == s.d.b[s.b0+y] }
	for k := -e + s.fStart; k <= e-s.fEnd; k += 2 {
		xf, yf := step(s.vf, s.offset+k, k, e, s.n, s.m, eq)
		switch {
		case xf > s.n:
			s.fEnd += 2 // off the right edge
		case yf > s.m:
			s.fStart += 2 // off the bottom edge
		case s.delta&1 != 0:
			if j := s.offset + s.delta - k; j >= 0 && j < len(s.vb) && s.vb[j] != -1 && xf >= s.n-s.vb[j] {
				return s.a0 + xf, s.b0 + yf, true
			}
		}
	}
	return 0, 0, false
}

// reverse runs edit e of the reverse search, on the reversed sequences.
// With an even delta the paths meet on a reverse step.
func (s *bisection) reverse(e int) (x, y int, ok bool) {
	eq := func(x, y int) bool { return s.d.a[s.a1-1-x] == s.d.b[s.b1-1-y] }
	for k := -e + s.bStart; k <= e-s.bEnd; k += 2 {
		xb, yb := step(s.vb, s.offset+k, k, e, s.n, s.m, eq)
		switch {
		case xb > s.n:
			s.bEnd += 2
		case yb > s.m:
			s.bStart += 2
		case s.delta&1 == 0:
			j := s.offset + s.delta - k
			if j < 0 || j >= len(s.vf) || s.vf[j] == -1 {
				continue
			}
			if xf := s.vf[j]; xf >= s.n-xb {
				return s.a0 + xf, s.b0 + xf - (j - s.offset), true
			}
		}
	}
	return 0, 0, false
}

// editKind is one step of an edit script.
type editKind byte

// Edit script steps.
const (
	editEqual  editKind = '='
	editDelete editKind = '-'
	editInsert editKind = '+'
)

// edit is one line of an edit script, with the a and b line numbers
// (0-based) before it is applied.
type edit struct {
	kind editKind
	a, b int
}

// editScript turns a matchLines result into the edit script from a to b,
// deletions before insertions within each change.
func editScript(match []int, na, nb int) []edit {
	var out []edit
	i, j := 0, 0
	for i < na || j < nb {
		switch {
		case i < na && match[i] < 0:
			out = append(out, edit{editDelete, i, j})
			i++
		case i < na && match[i] > j, i == na:
			out = append(out, edit{editInsert, i, j})
			j++
		default:
			out = append(out, edit{editEqual, i, j})
			i, j = i+1, j+1
		}
	}
	return out
}
