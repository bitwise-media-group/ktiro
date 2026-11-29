// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
)

// bodySpec is what a record's Markdown body must look like: an H1, then
// level-two sections drawn from a fixed list, in the list's order.
type bodySpec struct {
	// h1 checks the H1's text, returning a problem or "".
	h1 func(text string) string
	// h1Want describes the expected H1, for the missing-H1 message.
	h1Want string
	// sections are the allowed H2s, in order.
	sections []section
	// freeProse allows text right under the H1 and any H2s, in any order:
	// a body nothing reads.
	freeProse bool
}

// section is one allowed H2.
type section struct {
	name     string
	required bool
}

// Plan body: an H1 "Plan: <intent title>", whose title lint checks against
// intent.md, then Approach and Risks. The docs list Alternatives as
// optional without placing it; it goes last, after Risks.
var planBody = bodySpec{
	h1: func(text string) string {
		if t, ok := strings.CutPrefix(text, planH1Prefix); !ok || strings.TrimSpace(t) == "" {
			return "the H1 must be \"" + planH1Prefix + "<intent title>\""
		}
		return ""
	},
	h1Want: "# " + planH1Prefix + "<intent title>",
	sections: []section{
		{name: "Approach", required: true},
		{name: "Risks", required: true},
		{name: "Alternatives"},
	},
}

// planH1Prefix opens a plan's H1.
const planH1Prefix = "Plan: "

// intentBody is the intent body: an H1 equal to the title, then Request
// and the optional sections, in order.
func intentBody(title string) bodySpec {
	return bodySpec{
		h1:     equalH1("title", title),
		h1Want: "# " + title,
		sections: []section{
			{name: "Request", required: true},
			{name: "Context"},
			{name: "Out of scope"},
			{name: "References"},
		},
	}
}

// interruptionBody is the interruption body: an H1 equal to the header,
// then an optional Context.
func interruptionBody(header string) bodySpec {
	return bodySpec{
		h1:       equalH1("header", header),
		h1Want:   "# " + header,
		sections: []section{{name: "Context"}},
	}
}

// equalH1 checks that the H1 repeats the frontmatter field name.
func equalH1(name, want string) func(string) string {
	return func(text string) string {
		if want != "" && text != want { // a missing field is the schema's to report
			return "the H1 must equal the " + name + " " + quote(want)
		}
		return ""
	}
}

// quote double-quotes s for a message.
func quote(s string) string { return `"` + s + `"` }

// heading is one ATX (or setext) heading in a body.
type heading struct {
	level int
	text  string
	line  int
}

var (
	atxHeading = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	atxClose   = regexp.MustCompile(`(?:^|[ \t]+)#+[ \t]*$`)
	setextLine = regexp.MustCompile(`^ {0,3}(=+|-+)[ \t]*$`)
	fenceOpen  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	listOrQuot = regexp.MustCompile(`^ {0,3}([-*+]|[0-9]{1,9}[.)])([ \t]|$)|^ {0,3}>`)
)

// bodyLine is one line of a body, classified.
type bodyLine struct {
	n       int // file line
	text    string
	head    *heading
	setext  bool // head came from a setext underline on this line
	content bool // non-blank and not a heading
	code    bool // inside (or delimiting) a fenced code block
}

// scanBody classifies a body's lines. first is the file line the body
// starts on.
func scanBody(body []byte, first int) []bodyLine {
	raw := strings.Split(string(body), "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	lines := make([]bodyLine, 0, len(raw))
	var fenceChar byte
	fenceLen := 0
	for i, t := range raw {
		l := bodyLine{n: first + i, text: t}
		blank := strings.TrimSpace(t) == ""
		switch {
		case fenceLen > 0:
			l.code, l.content = true, !blank
			if m := fenceOpen.FindStringSubmatch(t); m != nil && m[1][0] == fenceChar && len(m[1]) >= fenceLen &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(t), string(fenceChar))) == "" {
				fenceLen = 0
			}
		case fenceOpen.MatchString(t):
			m := fenceOpen.FindStringSubmatch(t)
			fenceChar, fenceLen = m[1][0], len(m[1])
			l.code, l.content = true, true
		case atxHeading.MatchString(t):
			m := atxHeading.FindStringSubmatch(t)
			text := strings.TrimSpace(atxClose.ReplaceAllString(m[2], ""))
			if strings.Trim(m[2], "# \t") == "" {
				text = ""
			}
			l.head = &heading{level: len(m[1]), text: text, line: l.n}
		case setextLine.MatchString(t) && i > 0 && isParagraph(lines[i-1]):
			level := 2
			if strings.TrimSpace(t)[0] == '=' {
				level = 1
			}
			prev := &lines[i-1]
			prev.content = false
			l.head = &heading{level: level, text: strings.TrimSpace(prev.text), line: prev.n}
			l.setext = true
		default:
			l.content = !blank
		}
		lines = append(lines, l)
	}
	return lines
}

// isParagraph reports whether l can be the text of a setext heading.
func isParagraph(l bodyLine) bool {
	return l.content && !l.code && l.head == nil && !listOrQuot.MatchString(l.text) &&
		!strings.HasPrefix(l.text, "    ") && !strings.HasPrefix(l.text, "\t")
}

// checkBody checks a body's structure against spec and the plain,
// visible text rule, reporting on c. It returns the H1, or nil.
func checkBody(c *collector, first int, body []byte, spec bodySpec) *heading {
	lines := scanBody(body, first)
	checkPlainBody(c, lines)
	w := &bodyWalk{c: c, spec: spec, before: true, last: -1, seen: map[string]int{}}
	for _, l := range lines {
		w.line(l)
	}
	w.closeSection()

	at := first
	if w.h1 != nil {
		at = w.h1.line
	} else if w.before {
		// Nothing was reported yet: the body has no headings and no text.
		c.errorf(at, "the body has no H1: it must open with %s", spec.h1Want)
	}
	for _, s := range spec.sections {
		if s.required && w.seen[s.name] == 0 {
			c.errorf(at, "missing required section ## %s", s.name)
		}
	}
	return w.h1
}

// bodyWalk is checkBody's state as it walks a body's lines.
type bodyWalk struct {
	c    *collector
	spec bodySpec

	h1     *heading
	before bool           // no H1 or text has been seen yet
	opened bool           // an H2 has opened since the H1
	last   int            // the furthest section index seen, for ordering
	seen   map[string]int // section name -> line of its first H2

	open           *heading // the open section, nil before any or in an unknown one
	openHasContent bool
}

// line checks one body line.
func (w *bodyWalk) line(l bodyLine) {
	if l.setext {
		w.c.errorf(l.head.line, "setext headings are not allowed: write it as an ATX heading (%s %s)",
			strings.Repeat("#", l.head.level), l.head.text)
	}
	switch {
	case l.head == nil:
		if l.content {
			w.content(l.n)
		}
	case l.head.level == 1:
		w.heading1(l.head)
	case l.head.level == 2:
		w.heading2(l.head)
	default: // H3 and deeper belong to the open section
		w.content(l.head.line)
	}
}

// content handles text, or an H3, at line n.
func (w *bodyWalk) content(n int) {
	switch {
	case w.before:
		w.c.errorf(n, "the body must open with the H1 %s", w.spec.h1Want)
		w.before = false // report once
	case !w.opened && w.h1 != nil && !w.spec.freeProse:
		w.c.errorf(n, "text between the H1 and the first section: put it in a section")
		w.opened = true // report once
	default:
		w.openHasContent = true
	}
}

// heading1 handles an H1.
func (w *bodyWalk) heading1(h *heading) {
	if w.h1 != nil {
		w.c.errorf(h.line, "a second H1: the body has exactly one, at the top")
		return
	}
	if !w.before {
		w.c.errorf(h.line, "the H1 must be the first line of the body")
	}
	w.h1, w.before = h, false
	if msg := w.spec.h1(h.text); msg != "" {
		w.c.errorf(h.line, "%s", msg)
	}
}

// heading2 handles an H2: a known section, in order, once.
func (w *bodyWalk) heading2(h *heading) {
	if w.before {
		w.c.errorf(h.line, "the body must open with the H1 %s", w.spec.h1Want)
		w.before = false
	}
	w.closeSection()
	w.opened = true
	if w.spec.freeProse {
		w.open = h
		return
	}
	idx := slices.IndexFunc(w.spec.sections, func(s section) bool { return s.name == h.text })
	switch {
	case idx < 0:
		w.c.errorf(h.line, "unknown section ## %s: the sections are %s", h.text, sectionNames(w.spec))
		return
	case w.seen[h.text] > 0:
		w.c.errorf(h.line, "duplicate section ## %s (first at line %d)", h.text, w.seen[h.text])
	case idx < w.last:
		w.c.errorf(h.line, "## %s is out of order: the sections are %s", h.text, sectionNames(w.spec))
	}
	if w.seen[h.text] == 0 {
		w.seen[h.text] = h.line
	}
	w.last = max(w.last, idx)
	w.open = h
}

// closeSection warns when the section just closed was empty.
func (w *bodyWalk) closeSection() {
	if w.open != nil && !w.openHasContent {
		w.c.warnf(w.open.line, "## %s is empty", w.open.text)
	}
	w.open, w.openHasContent = nil, false
}

// sectionNames lists a spec's sections for a message.
func sectionNames(spec bodySpec) string {
	var b bytes.Buffer
	for i, s := range spec.sections {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("## " + s.name)
		if !s.required {
			b.WriteString(" (optional)")
		}
	}
	b.WriteString(", in that order")
	return b.String()
}
