// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Command migrate-intents converts the patchy-port intents of
// bitwise-media-group/intents (intents/NNN-slug.md) into ktiro intent
// records (intents/0NNN-slug/intent.md) in a ktiro intents repository. It is
// a one-off, kept for provenance; the field mapping is the one agreed in
// docs/records/intent.md, "Migrating the patchy-port intents".
//
// Usage:
//
//	go run ./hack/migrate-intents -from <intents checkout>/intents -to <ktiro-intents checkout> [-check]
//
// Every file is built in code, written through records.Render, and
// validated with records.Check before anything is written. The output is a
// pure function of the input, so a second run changes nothing; -check
// writes nothing and exits 1 when any file would change.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/bitwise-media-group/ktiro/internal/records"
)

// author is the subject id of the person who wrote the patchy-port intents.
const author = "sub_01M8JBCDBDJV0YVYHETWN78B2R"

// product is the product every patchy-port intent is filed under.
const product = "patchy"

// portTag marks every migrated intent, beside its old area.
const portTag = "patchy-port"

// The old body's sections, in the order the old contract requires them.
const (
	secRequest    = "What should change, and why?"
	secDone       = "How will we know it is done?"
	secInvariants = "Isolation invariants"
	secOutOfScope = "Out of scope"
	secDependsOn  = "Depends on"
	secReferences = "References"
	secQuestions  = "Open questions"
)

var oldSections = []string{secRequest, secDone, secInvariants, secOutOfScope, secDependsOn, secReferences, secQuestions}

// sizings maps the old effort onto placeholder sizings for the definer to
// revisit. The schema requires contextFit beside turns.
var sizings = map[string]records.Sizing{
	"medium": {Turns: 150, ContextFit: 0.5},
	"high":   {Turns: 300, ContextFit: 0.9},
}

// oldIntent is the frontmatter of an intent in bitwise-media-group/intents.
type oldIntent struct {
	ID           string   `yaml:"id"`
	Slug         string   `yaml:"slug"`
	Title        string   `yaml:"title"`
	Project      string   `yaml:"project"`
	Repositories []string `yaml:"repositories"`
	Phase        int      `yaml:"phase"`
	Area         string   `yaml:"area"`
	Effort       string   `yaml:"effort"`
	Status       string   `yaml:"status"`
	DependsOn    []string `yaml:"depends_on"`
	Refs         []string `yaml:"refs"`
	Issue        *string  `yaml:"issue"`

	path     string
	sections map[string]string
}

// key is the id-slug name other old intents use in depends_on.
func (o *oldIntent) key() string { return o.ID + "-" + o.Slug }

var (
	oldFileName = regexp.MustCompile(`^[0-9]{3}-[a-z0-9-]+\.md$`)
	oldID       = regexp.MustCompile(`^[0-9]{3}$`)
	repoURL     = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+?)(?:\.git)?/?$`)
)

func main() {
	from := flag.String("from", "", "the intents/ directory of a bitwise-media-group/intents checkout")
	to := flag.String("to", "", "the root of a ktiro intents repository (holding intents/)")
	check := flag.Bool("check", false, "write nothing; exit 1 when any file would change")
	flag.Parse()
	if *from == "" || *to == "" || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	changed, err := run(*from, *to, *check)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrate-intents:", err)
		os.Exit(1)
	}
	if *check && changed > 0 {
		os.Exit(1)
	}
}

// run migrates every old intent under from into to, returning how many
// files were (or, with check, would be) written.
func run(from, to string, check bool) (int, error) {
	olds, err := load(from)
	if err != nil {
		return 0, err
	}
	ids := map[string]string{}
	for _, o := range olds {
		ids[o.key()] = newID(o.ID)
	}
	changed := 0
	for _, o := range olds {
		in, err := convert(o, ids)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", o.path, err)
		}
		n, err := write(to, in, check)
		if err != nil {
			return changed, err
		}
		changed += n
	}
	verb := "wrote"
	if check {
		verb = "would write"
	}
	fmt.Printf("%d intents: %s %d, %d unchanged\n", len(olds), verb, changed, len(olds)-changed)
	return changed, nil
}

// newID zero-pads an old three-digit id to ktiro's four.
func newID(id string) string { return "0" + id }

// load parses every NNN-slug.md under dir, in id order.
func load(dir string) ([]*oldIntent, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var olds []*oldIntent
	for _, e := range entries {
		if e.IsDir() || !oldFileName.MatchString(e.Name()) {
			continue
		}
		o, err := parseOld(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		olds = append(olds, o)
	}
	if len(olds) == 0 {
		return nil, fmt.Errorf("%s: no NNN-slug.md intents", dir)
	}
	return olds, nil
}

// parseOld reads one old intent: its frontmatter, strictly, and its body
// split into the old sections, which must be exactly the old contract's.
func parseOld(path string) (*oldIntent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	front, body, _, err := records.Split(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	o := &oldIntent{path: path}
	if err := yaml.Load(front, o, yaml.WithKnownFields()); err != nil {
		return nil, fmt.Errorf("%s: frontmatter: %w", path, err)
	}
	if !oldID.MatchString(o.ID) || filepath.Base(path) != o.key()+".md" {
		return nil, fmt.Errorf("%s: id %q and slug %q do not name the file", path, o.ID, o.Slug)
	}
	h1, sections, order, err := splitSections(string(body))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if want := "[" + o.Project + "] " + o.Title; h1 != want {
		return nil, fmt.Errorf("%s: H1 %q, want %q", path, h1, want)
	}
	if !slices.Equal(order, oldSections) {
		return nil, fmt.Errorf("%s: sections %q, want %q", path, order, oldSections)
	}
	o.sections = sections
	return o, nil
}

// splitSections returns the body's H1 text and the text under each H2,
// with its surrounding blank lines trimmed, and the H2s in order.
func splitSections(body string) (h1 string, sections map[string]string, order []string, err error) {
	sections = map[string]string{}
	current := ""
	var text strings.Builder
	flush := func() {
		if current != "" {
			sections[current] = strings.Trim(text.String(), "\n")
		}
		text.Reset()
	}
	for line := range strings.Lines(body) {
		switch {
		case strings.HasPrefix(line, "# ") && h1 == "" && current == "":
			h1 = strings.TrimSpace(line[2:])
		case strings.HasPrefix(line, "## "):
			flush()
			current = strings.TrimSpace(line[3:])
			if _, dup := sections[current]; dup {
				return "", nil, nil, fmt.Errorf("duplicate section %q", current)
			}
			order = append(order, current)
		case current == "":
			if strings.TrimSpace(line) != "" {
				return "", nil, nil, fmt.Errorf("text before the first section: %q", line)
			}
		default:
			text.WriteString(line)
		}
	}
	flush()
	return h1, sections, order, nil
}

// convert builds the ktiro intent for an old one. ids maps every old
// NNN-slug key to its new id.
func convert(o *oldIntent, ids map[string]string) (*records.Intent, error) {
	if o.Status != "proposed" {
		return nil, fmt.Errorf("status %q: only proposed intents migrate mechanically", o.Status)
	}
	sizing, ok := sizings[o.Effort]
	if !ok {
		return nil, fmt.Errorf("effort %q has no agreed sizing", o.Effort)
	}
	repos, err := repositories(o.Repositories)
	if err != nil {
		return nil, err
	}
	deps := make([]string, 0, len(o.DependsOn))
	for _, d := range o.DependsOn {
		id, ok := ids[d]
		if !ok {
			return nil, fmt.Errorf("depends_on %q: no such intent", d)
		}
		deps = append(deps, id)
	}
	outcome, err := outcomes(o.sections[secDone])
	if err != nil {
		return nil, err
	}
	return &records.Intent{
		APIVersion:   records.APIVersion,
		Kind:         records.KindIntent,
		ID:           newID(o.ID),
		Slug:         o.Slug,
		Title:        o.Title,
		Product:      product,
		Author:       author,
		Repositories: repos,
		DependsOn:    nilIfEmpty(deps),
		Milestone:    fmt.Sprintf("patchy-phase-%d", o.Phase),
		Tags:         []string{o.Area, portTag},
		Sizing:       &sizing,
		Outcome:      outcome,
		Body:         body(o),
	}, nil
}

// nilIfEmpty returns nil for an empty list, so Render leaves the field out
// rather than writing [].
func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// repositories turns GitHub URLs into owner/name.
func repositories(urls []string) ([]string, error) {
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		m := repoURL.FindStringSubmatch(u)
		if m == nil {
			return nil, fmt.Errorf("repository %q is not a GitHub repository URL", u)
		}
		out = append(out, m[1])
	}
	return nilIfEmpty(out), nil
}

// outcomes turns the old checklist into the outcome rubric: one item per
// "- [ ]" checkbox, continuation lines joined with single spaces.
func outcomes(checklist string) ([]records.Outcome, error) {
	var texts []string
	for line := range strings.Lines(checklist) {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
		case strings.HasPrefix(line, "- [ ] "):
			texts = append(texts, strings.TrimSpace(strings.TrimPrefix(line, "- [ ] ")))
		case len(texts) > 0 && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			texts[len(texts)-1] += " " + t
		default:
			return nil, fmt.Errorf("%s: line %q is not a checkbox or its continuation", secDone, t)
		}
	}
	if len(texts) == 0 {
		return nil, fmt.Errorf("%s: no checkboxes", secDone)
	}
	out := make([]records.Outcome, len(texts))
	for n, t := range texts {
		out[n] = records.Outcome{ID: fmt.Sprintf("O%d", n+1), Text: t, Check: "tests"}
	}
	return out, nil
}

// body builds the new Markdown body: the H1 (the title, without the old
// "[project] " prefix), Request, Context (the
// invariants, then Depends on and Open questions as subsections), Out of
// scope and References, each section's text carried over verbatim.
func body(o *oldIntent) []byte {
	var b bytes.Buffer
	b.WriteString("\n# " + o.Title + "\n")
	section := func(level, name, text string) {
		if text != "" {
			b.WriteString("\n" + level + " " + name + "\n\n" + text + "\n")
		}
	}
	section("##", "Request", o.sections[secRequest])
	section("##", "Context", o.sections[secInvariants])
	deps := o.sections[secDependsOn]
	if deps == "- None." { // nothing to say: the intent depends on nothing
		deps = ""
	}
	section("###", "Depends on", deps)
	section("###", "Open questions", o.sections[secQuestions])
	section("##", "Out of scope", o.sections[secOutOfScope])
	refs := make([]string, 0, len(o.Refs)+1)
	for _, r := range o.Refs {
		refs = append(refs, "- "+r)
	}
	if r := o.sections[secReferences]; r != "" {
		refs = append(refs, r)
	}
	section("##", "References", strings.Join(refs, "\n"))
	return b.Bytes()
}

// write renders in into root/intents/<id>-<slug>/intent.md, after checking
// that the rendered file is a valid, canonical record. It returns 1 when
// the file was (or would be) written, 0 when it was already identical.
func write(root string, in *records.Intent, check bool) (int, error) {
	data, err := records.Render(in)
	if err != nil {
		return 0, err
	}
	name := in.ID + "-" + in.Slug
	rel := records.IntentsDir + "/" + name + "/" + records.IntentFile
	if err := validate(rel, data); err != nil {
		return 0, err
	}
	dir := filepath.Join(root, records.IntentsDir)
	if err := sameIDElsewhere(dir, in.ID, name); err != nil {
		return 0, err
	}
	p := filepath.Join(dir, name, records.IntentFile)
	old, err := os.ReadFile(p)
	switch {
	case err == nil && bytes.Equal(old, data):
		return 0, nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return 0, err
	case check:
		fmt.Println("would write", p)
		return 1, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return 0, err
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return 0, err
	}
	fmt.Println("wrote", p)
	return 1, nil
}

// validate checks a rendered intent as `ktiro lint` would check the file on
// its own, printing warnings, and that it is canonical: Parse then Render
// gives the same bytes.
func validate(rel string, data []byte) error {
	rec, ds := records.Check(rel, data)
	if errs := ds.Errors(); len(errs) > 0 {
		return fmt.Errorf("%s:\n%w", rel, errs)
	}
	for _, d := range ds {
		fmt.Fprintln(os.Stderr, d)
	}
	again, err := records.Render(rec)
	if err != nil {
		return err
	}
	if !bytes.Equal(again, data) {
		return fmt.Errorf("%s: Render is not canonical: Parse then Render changes the file", rel)
	}
	return nil
}

// sameIDElsewhere refuses to write intent id when another intents/
// directory already uses it, so the migration never collides with an
// intent written by hand or by another agent.
func sameIDElsewhere(dir, id, name string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != name && strings.HasPrefix(e.Name(), id+"-") {
			return fmt.Errorf("%s: id %s is already used by %s", filepath.Join(dir, name), id, e.Name())
		}
	}
	return nil
}
