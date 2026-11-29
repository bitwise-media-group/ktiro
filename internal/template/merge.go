// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"slices"
	"strings"
)

// Conflict markers, in git's diff3 style: the base section shows what both
// sides started from, which is what a person or an agent needs to resolve
// the conflict.
const (
	markerOurs   = "<<<<<<<"
	markerBase   = "|||||||"
	markerSep    = "======="
	markerTheirs = ">>>>>>>"
)

// mergeLabels name the three sides in conflict markers.
type mergeLabels struct {
	ours, base, theirs string
}

// merge3 is a diff3 line merge: it applies the changes from base to theirs
// onto ours. Regions only one side changed take that side; regions both
// sides changed identically take the change once; regions both changed
// differently become conflicts, written between git-style markers. It
// reports whether the merge was clean.
//
// The algorithm is diff3's: align ours and theirs each with base, walk the
// base lines both sides keep unchanged (stable), and treat the runs between
// them (unstable) one at a time, as in Khanna, Kunal and Pierce, "A Formal
// Investigation of Diff3" (2007). As in git, changes to adjacent lines with
// no unchanged line between them are one region, so they conflict.
func merge3(base, ours, theirs string, labels mergeLabels) (string, bool) {
	o, a, b := splitLines(base), splitLines(ours), splitLines(theirs)
	ma, mb := matchLines(o, a), matchLines(o, b)
	var out strings.Builder
	clean := true
	io, ia, ib := 0, 0, 0
	for {
		// The stable run: base lines both sides keep, in place.
		for io < len(o) && ma[io] == ia && mb[io] == ib {
			out.WriteString(o[io])
			io, ia, ib = io+1, ia+1, ib+1
		}
		// The unstable region runs to the next base line both sides keep.
		jo := io
		for jo < len(o) && (ma[jo] < 0 || mb[jo] < 0) {
			jo++
		}
		ja, jb := len(a), len(b)
		if jo < len(o) {
			ja, jb = ma[jo], mb[jo]
		}
		if !mergeRegion(&out, o[io:jo], a[ia:ja], b[ib:jb], labels) {
			clean = false
		}
		if jo == len(o) {
			return out.String(), clean
		}
		io, ia, ib = jo, ja, jb
	}
}

// mergeRegion writes the merge of one unstable region and reports whether it
// merged cleanly.
func mergeRegion(out *strings.Builder, o, a, b []string, labels mergeLabels) bool {
	switch {
	case slices.Equal(o, a):
		writeLines(out, b)
	case slices.Equal(o, b), slices.Equal(a, b):
		writeLines(out, a)
	default:
		writeConflictSide(out, markerOurs, labels.ours, a)
		writeConflictSide(out, markerBase, labels.base, o)
		writeConflictSide(out, markerSep, "", b)
		writeMarker(out, markerTheirs, labels.theirs)
		return false
	}
	return true
}

// writeLines writes lines as they are.
func writeLines(out *strings.Builder, lines []string) {
	for _, l := range lines {
		out.WriteString(l)
	}
}

// writeConflictSide writes a marker line, then lines. A last line without a
// newline gets one, so the next marker starts its own line.
func writeConflictSide(out *strings.Builder, marker, label string, lines []string) {
	writeMarker(out, marker, label)
	for _, l := range lines {
		out.WriteString(l)
		if !strings.HasSuffix(l, "\n") {
			out.WriteByte('\n')
		}
	}
}

// writeMarker writes one conflict-marker line.
func writeMarker(out *strings.Builder, marker, label string) {
	out.WriteString(marker)
	if label != "" {
		out.WriteByte(' ')
		out.WriteString(label)
	}
	out.WriteByte('\n')
}
