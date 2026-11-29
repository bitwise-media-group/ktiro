// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"strings"
	"testing"
)

var testLabels = mergeLabels{ours: "current", base: "base t@1.0.0", theirs: "next t@1.1.0"}

func TestSplitLines(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{"a\n", []string{"a\n"}},
		{"a\nb", []string{"a\n", "b"}},
		{"\n\n", []string{"\n", "\n"}},
	}
	for _, tt := range tests {
		got := splitLines(tt.in)
		if strings.Join(got, "|") != strings.Join(tt.want, "|") || len(got) != len(tt.want) {
			t.Errorf("splitLines(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestMatchLines(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		lcs  int
	}{
		{"equal", "a\nb\nc\n", "a\nb\nc\n", 3},
		{"empty a", "", "a\n", 0},
		{"empty b", "a\n", "", 0},
		{"disjoint", "a\nb\n", "c\nd\n", 0},
		{"insert middle", "a\nc\n", "a\nb\nc\n", 2},
		{"delete middle", "a\nb\nc\n", "a\nc\n", 2},
		{"replace ends", "x\nb\nc\ny\n", "p\nb\nc\nq\n", 2},
		{"classic", "a\nb\nc\na\nb\nb\na\n", "c\nb\na\nb\na\nc\n", 4},
		{"odd delta", "a\nb\nc\nd\ne\n", "x\nb\nd\ny\n", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := splitLines(tt.a), splitLines(tt.b)
			match := matchLines(a, b)
			checkMatch(t, a, b, match)
			if got := countMatches(match); got != tt.lcs {
				t.Errorf("matched %d lines, want %d", got, tt.lcs)
			}
		})
	}
}

func TestMerge3(t *testing.T) {
	tests := []struct {
		name               string
		base, ours, theirs string
		want               string
		clean              bool
	}{
		{"no changes", "a\nb\n", "a\nb\n", "a\nb\n", "a\nb\n", true},
		{"theirs only", "a\nb\nc\n", "a\nb\nc\n", "a\nB\nc\n", "a\nB\nc\n", true},
		{"ours only", "a\nb\nc\n", "a\nB\nc\n", "a\nb\nc\n", "a\nB\nc\n", true},
		{"same change", "a\nb\nc\n", "a\nX\nc\n", "a\nX\nc\n", "a\nX\nc\n", true},
		{
			"separate changes", "1\n2\n3\n4\n5\n", "one\n2\n3\n4\n5\n", "1\n2\n3\n4\nfive\n",
			"one\n2\n3\n4\nfive\n", true,
		},
		{"insert and delete", "a\nb\nc\nd\n", "a\nnew\nb\nc\nd\n", "a\nb\nc\n", "a\nnew\nb\nc\n", true},
		{
			"overlap", "a\nb\nc\n", "a\nours\nc\n", "a\ntheirs\nc\n",
			"a\n<<<<<<< current\nours\n||||||| base t@1.0.0\nb\n=======\ntheirs\n>>>>>>> next t@1.1.0\nc\n", false,
		},
		{
			"adjacent changes conflict", "a\nb\nc\n", "a\nB\nc\n", "a\nb\nC\n",
			"a\n<<<<<<< current\nB\nc\n||||||| base t@1.0.0\nb\nc\n=======\nb\nC\n>>>>>>> next t@1.1.0\n", false,
		},
		{
			"no final newline", "a\nb", "a\nours", "a\ntheirs",
			"a\n<<<<<<< current\nours\n||||||| base t@1.0.0\nb\n=======\ntheirs\n>>>>>>> next t@1.1.0\n", false,
		},
		{
			"both added from empty", "", "x\n", "y\n",
			"<<<<<<< current\nx\n||||||| base t@1.0.0\n=======\ny\n>>>>>>> next t@1.1.0\n", false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, clean := merge3(tt.base, tt.ours, tt.theirs, testLabels)
			if got != tt.want || clean != tt.clean {
				t.Errorf("merge3() = %q, %v; want %q, %v", got, clean, tt.want, tt.clean)
			}
		})
	}
}

func TestWriteUnified(t *testing.T) {
	tests := []struct {
		name, a, b, want string
	}{
		{"equal", "a\n", "a\n", ""},
		{"add to empty", "", "a\nb\n", "@@ -0,0 +1,2 @@\n+a\n+b\n"},
		{"delete all", "a\n", "", "@@ -1 +0,0 @@\n-a\n"},
		{
			"change with context", "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "1\n2\n3\n4\nfive\n6\n7\n8\n9\n",
			"@@ -2,7 +2,7 @@\n 2\n 3\n 4\n-5\n+five\n 6\n 7\n 8\n",
		},
		{
			"two hunks", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n", "one\n2\n3\n4\n5\n6\n7\n8\n9\nten\n",
			"@@ -1,4 +1,4 @@\n-1\n+one\n 2\n 3\n 4\n@@ -7,4 +7,4 @@\n 7\n 8\n 9\n-10\n+ten\n",
		},
		{"no newline", "a", "b", "@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n\\ No newline at end of file\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf strings.Builder
			if err := writeUnified(&buf, tt.a, tt.b); err != nil {
				t.Fatal(err)
			}
			if buf.String() != tt.want {
				t.Errorf("writeUnified() =\n%s\nwant\n%s", buf.String(), tt.want)
			}
		})
	}
}

// FuzzMatchLines checks that the Myers alignment is a valid common
// subsequence and as long as the quadratic dynamic-programming LCS.
func FuzzMatchLines(f *testing.F) {
	f.Add("a\nb\nc\na\nb\nb\na\n", "c\nb\na\nb\na\nc\n")
	f.Add("", "x\n")
	f.Add("x\ny\nz", "z\ny\nx")
	f.Fuzz(func(t *testing.T, x, y string) {
		a, b := fuzzLines(x), fuzzLines(y)
		match := matchLines(a, b)
		checkMatch(t, a, b, match)
		if got, want := countMatches(match), lcsLength(a, b); got != want {
			t.Fatalf("matched %d lines of %q and %q, want %d", got, a, b, want)
		}
	})
}

// FuzzMerge3 checks the merge's algebra: a side equal to the base yields
// the other side, identical sides yield that side, and all are clean.
func FuzzMerge3(f *testing.F) {
	f.Add("a\nb\nc\n", "a\nB\nc\n", "a\nb\nC\n")
	f.Add("1\n2\n3\n4\n5\n", "one\n2\n3\n4\n5\n", "1\n2\n3\n4\nfive\n")
	f.Add("", "x", "y")
	f.Fuzz(func(t *testing.T, base, ours, theirs string) {
		base, ours, theirs = fuzzText(base), fuzzText(ours), fuzzText(theirs)
		for _, c := range []struct{ o, a, b, want string }{
			{base, base, theirs, theirs},
			{base, ours, base, ours},
			{base, ours, ours, ours},
		} {
			if got, clean := merge3(c.o, c.a, c.b, testLabels); got != c.want || !clean {
				t.Fatalf("merge3(%q, %q, %q) = %q, %v; want %q, clean", c.o, c.a, c.b, got, clean, c.want)
			}
		}
		got, clean := merge3(base, ours, theirs, testLabels)
		if clean && strings.Contains(got, markerOurs+" ") {
			t.Fatalf("clean merge %q has conflict markers", got)
		}
	})
}

// fuzzLines maps fuzz input onto a small alphabet of lines, so inputs share
// lines often enough to exercise the alignment.
func fuzzLines(s string) []string {
	return splitLines(fuzzText(s))
}

// fuzzText is s with every byte mapped to one of a few lines, keeping the
// fuzzer's bytes meaningful and the lines collision-prone.
func fuzzText(s string) string {
	if len(s) > 64 {
		s = s[:64]
	}
	var b strings.Builder
	for i := range len(s) {
		b.WriteByte('a' + s[i]%4)
		b.WriteByte('\n')
	}
	return b.String()
}

// checkMatch fails unless match aligns equal lines in strictly increasing
// order.
func checkMatch(t *testing.T, a, b []string, match []int) {
	t.Helper()
	if len(match) != len(a) {
		t.Fatalf("len(match) = %d, want %d", len(match), len(a))
	}
	last := -1
	for i, j := range match {
		if j < 0 {
			continue
		}
		if j <= last || j >= len(b) || a[i] != b[j] {
			t.Fatalf("bad match %d -> %d in %q / %q (match %v)", i, j, a, b, match)
		}
		last = j
	}
}

// countMatches counts the matched lines.
func countMatches(match []int) int {
	n := 0
	for _, j := range match {
		if j >= 0 {
			n++
		}
	}
	return n
}

// lcsLength is the textbook O(nm) longest common subsequence length.
func lcsLength(a, b []string) int {
	prev, cur := make([]int, len(b)+1), make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(cur[j], prev[j+1])
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
