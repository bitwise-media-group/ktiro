// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Layout of a tenant's intents repository.
const (
	// IntentsDir holds one directory per intent, named <id>-<slug>.
	IntentsDir = "intents"
	// IntentFile is an intent directory's intent.md.
	IntentFile = "intent.md"
	// PlanFile is an intent directory's plan.md.
	PlanFile = "plan.md"
	// HILDir holds an intent's interruptions and gates.
	HILDir = "hil"
	// RunsDir holds an intent's run reports, one per phase.
	RunsDir = "runs"
	// EvidenceDir holds an intent's evidence manifest and blobs.
	EvidenceDir = "evidence"
)

var (
	// intentDirName is <id>-<slug>.
	intentDirName = regexp.MustCompile(`^([0-9]{4,})-([a-z0-9]+(?:-[a-z0-9]+)*)$`)
	// hilFile is hil/NNN-interruption.md or hil/NNN-gate.md; the two share
	// one number sequence.
	hilFile = regexp.MustCompile(`^([0-9]{3,})-(interruption|gate)\.md$`)
	// runFile is runs/<phase>.md. The runs schema is still in review, so
	// any kebab-case phase name is accepted for now.
	runFile = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*\.md$`)
)

// LintOptions configure [Lint].
type LintOptions struct {
	// DefinitionApproved reports whether the hil/ of the intent directory
	// dir (slash-separated, relative to the linted tree) records an approved
	// definition gate, which makes the fields under the intent schema's
	// $defs/defined required. Nil uses the gates Lint parses: an
	// intent-accepted gate decided approved or auto-skipped, as
	// [DefinitionApproved] reads them.
	//
	// Independently of the gate, an intent with a plan.md must be defined:
	// the planner works from a defined intent.
	DefinitionApproved func(dir string) (bool, error)
}

// DefinitionApproved returns the DefinitionApproved seam over fsys: it
// reports whether dir/hil/ holds a valid intent-accepted gate decided
// approved or auto-skipped. Gate files that do not parse do not count.
func DefinitionApproved(fsys fs.FS) func(dir string) (bool, error) {
	return func(dir string) (bool, error) {
		hil := path.Join(dir, HILDir)
		entries, err := fs.ReadDir(fsys, hil)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		for _, e := range entries {
			if m := hilFile.FindStringSubmatch(e.Name()); m == nil || m[2] != "gate" || e.IsDir() {
				continue
			}
			p := path.Join(hil, e.Name())
			data, err := fs.ReadFile(fsys, p)
			if err != nil {
				return false, err
			}
			if g, err := ParseGate(p, data); err == nil && g.Gate == GateIntentAccepted && g.Passed() {
				return true, nil
			}
		}
		return false, nil
	}
}

// intentDir is one intents/<id>-<slug> directory and what was parsed in it.
type intentDir struct {
	dir    string // slash path, e.g. intents/0001-example
	nameID string // the id in the directory name, or "" when it is malformed

	intentPath string
	intentData []byte
	intent     *Intent

	planPath string // "" when there is no plan.md
	plan     *Plan

	interruptions []*Interruption
	gates         []*Gate
	// hil maps each NNN to the hil/ files using it.
	hil map[int][]string
}

// id is the intent's id: from intent.md when it parsed, else from the
// directory name.
func (d *intentDir) id() string {
	if d.intent != nil {
		return d.intent.ID
	}
	return d.nameID
}

// Lint checks every record in an intents repository: each file on its own
// (as [Check] does), then the rules across files. fsys is the repository's
// root, holding intents/. Diagnostics name slash paths relative to it and
// are sorted. The error is for failures to read fsys, not for findings.
func Lint(fsys fs.FS, opts LintOptions) (Diagnostics, error) {
	var ds Diagnostics
	entries, err := fs.ReadDir(fsys, IntentsDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Diagnostics{{Path: IntentsDir, Severity: SeverityError,
			Message: "no intents/ directory: this is not an intents repository"}}, nil
	case err != nil:
		return nil, err
	}
	var dirs []*intentDir
	for _, e := range entries {
		p := path.Join(IntentsDir, e.Name())
		switch {
		case ignorable(e.Name()):
		case !e.IsDir():
			if e.Name() != "README.md" {
				ds = append(ds, warning(p, "unknown file: intents/ holds only <id>-<slug> directories"))
			}
		default:
			d, dds, err := readIntentDir(fsys, p, opts)
			if err != nil {
				return nil, err
			}
			ds = append(ds, dds...)
			dirs = append(dirs, d)
		}
	}
	ds = append(ds, crossCheck(dirs)...)
	ds.Sort()
	return ds, nil
}

// ignorable reports whether a name is one lint skips anywhere: dotfiles
// such as .gitkeep, which keeps an empty directory in git.
func ignorable(name string) bool { return strings.HasPrefix(name, ".") }

func warning(p, msg string) Diagnostic {
	return Diagnostic{Path: p, Severity: SeverityWarning, Message: msg}
}

// readIntentDir parses the records in one intent directory and runs the
// checks that need only that directory.
func readIntentDir(fsys fs.FS, dir string, opts LintOptions) (*intentDir, Diagnostics, error) {
	d := &intentDir{dir: dir, hil: map[int][]string{}}
	c := &collector{path: dir}
	if m := intentDirName.FindStringSubmatch(path.Base(dir)); m != nil {
		d.nameID = m[1]
	} else {
		c.errorf(0, "the directory name must be <id>-<slug>, e.g. 0001-export-invoices")
	}
	hilFiles, ds, err := listIntentDir(fsys, d)
	if err != nil {
		return nil, nil, err
	}
	// hil/ first: its gates decide whether the intent must be defined.
	for _, p := range hilFiles {
		rec, rds, err := checkFile(fsys, p, hilKind(p))
		if err != nil {
			return nil, nil, err
		}
		ds = append(ds, rds...)
		switch r := rec.(type) {
		case *Interruption:
			d.interruptions = append(d.interruptions, r)
		case *Gate:
			d.gates = append(d.gates, r)
			ds = append(ds, checkGateSubjects(fsys, d, r)...)
		}
	}
	if d.intentPath == "" {
		c.errorf(0, "missing %s", IntentFile)
	} else if d.intentData, err = fs.ReadFile(fsys, d.intentPath); err != nil {
		return nil, nil, err
	} else {
		rec, ids := check(d.intentPath, d.intentData, KindIntent)
		ds = append(ds, ids...)
		if rec != nil {
			d.intent = rec.(*Intent)
			reason, err := definedReason(d, opts)
			if err != nil {
				return nil, nil, err
			}
			if reason != "" {
				ds = append(ds, checkDefined(d.intent, reason)...)
			}
		}
	}
	if d.planPath != "" {
		rec, pds, err := checkFile(fsys, d.planPath, KindPlan)
		if err != nil {
			return nil, nil, err
		}
		ds = append(ds, pds...)
		if rec != nil {
			d.plan = rec.(*Plan)
		}
	}
	return d, append(ds, c.diags...), nil
}

// checkFile reads and checks one record of kind.
func checkFile(fsys fs.FS, p, kind string) (Record, Diagnostics, error) {
	data, err := fs.ReadFile(fsys, p)
	if err != nil {
		return nil, nil, err
	}
	rec, ds := check(p, data, kind)
	return rec, ds, nil
}

// listIntentDir classifies an intent directory's entries, recording
// intent.md and plan.md on d, warning about unknown files, and returning
// the hil/ records to parse.
func listIntentDir(fsys fs.FS, d *intentDir) ([]string, Diagnostics, error) {
	entries, err := fs.ReadDir(fsys, d.dir)
	if err != nil {
		return nil, nil, err
	}
	const holds = "an intent holds intent.md, plan.md, hil/, runs/ and evidence/"
	var ds Diagnostics
	var hilFiles []string
	for _, e := range entries {
		p := path.Join(d.dir, e.Name())
		var wds Diagnostics
		switch {
		case ignorable(e.Name()):
		case e.Name() == IntentFile && !e.IsDir():
			d.intentPath = p
		case e.Name() == PlanFile && !e.IsDir():
			d.planPath = p
		case e.Name() == HILDir && e.IsDir():
			hilFiles, wds, err = readHIL(fsys, p, d)
		case e.Name() == RunsDir && e.IsDir():
			wds, err = readFlat(fsys, p, runFile, "runs/ holds <phase>.md reports")
		case e.Name() == EvidenceDir && e.IsDir():
			// The evidence manifest is still in review: anything goes.
		case e.IsDir():
			wds = Diagnostics{warning(p, "unknown directory: "+holds)}
		default:
			wds = Diagnostics{warning(p, "unknown file: "+holds)}
		}
		if err != nil {
			return nil, nil, err
		}
		ds = append(ds, wds...)
	}
	return hilFiles, ds, nil
}

// hilKind is the record kind a hil/ file name says it holds.
func hilKind(p string) string {
	if hilFile.FindStringSubmatch(path.Base(p))[2] == "gate" {
		return KindGate
	}
	return KindInterruption
}

// readHIL classifies hil/'s files, recording each NNN, and returns the
// interruption and gate files to parse.
func readHIL(fsys fs.FS, dir string, d *intentDir) ([]string, Diagnostics, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	var ds Diagnostics
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		m := hilFile.FindStringSubmatch(e.Name())
		switch {
		case ignorable(e.Name()):
		case e.IsDir() || m == nil:
			ds = append(ds, warning(p, "unknown file: hil/ holds NNN-interruption.md and NNN-gate.md"))
		default:
			n, _ := strconv.Atoi(m[1])
			d.hil[n] = append(d.hil[n], p)
			files = append(files, p)
		}
	}
	return files, ds, nil
}

// readFlat warns about anything in dir that is not a file matching want.
func readFlat(fsys fs.FS, dir string, want *regexp.Regexp, holds string) (Diagnostics, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var ds Diagnostics
	for _, e := range entries {
		if !ignorable(e.Name()) && (e.IsDir() || !want.MatchString(e.Name())) {
			ds = append(ds, warning(path.Join(dir, e.Name()), "unknown file: "+holds))
		}
	}
	return ds, nil
}

// definedReason says why an intent must carry its definition-stage fields,
// or "" when it need not yet.
func definedReason(d *intentDir, opts LintOptions) (string, error) {
	var approved bool
	if opts.DefinitionApproved != nil {
		var err error
		if approved, err = opts.DefinitionApproved(d.dir); err != nil {
			return "", fmt.Errorf("%s: reading the definition gate: %w", d.dir, err)
		}
	} else {
		approved = slices.ContainsFunc(d.gates, func(g *Gate) bool { return g.Gate == GateIntentAccepted && g.Passed() })
	}
	switch {
	case approved:
		return "the intent-accepted gate has passed", nil
	case d.planPath != "":
		return "plan.md exists, so the intent must be defined", nil
	}
	return "", nil
}

// checkDefined applies the intent schema's $defs/defined.
func checkDefined(in *Intent, reason string) Diagnostics {
	c := &collector{path: in.src.path}
	validate(c, in.src.front, mustSchemas().defined)
	for i := range c.diags {
		c.diags[i].Message += " (" + reason + ")"
	}
	return c.diags
}

// crossCheck runs the rules that span files: unique ids, references to
// other intents, and each plan and interruption against its intent.
func crossCheck(dirs []*intentDir) Diagnostics {
	var ds Diagnostics
	known := map[string]bool{}
	byID := map[string][]*intentDir{}
	for _, d := range dirs {
		if id := d.id(); id != "" {
			known[id] = true
			byID[id] = append(byID[id], d)
		}
	}
	for _, d := range dirs {
		in := d.intent
		if in == nil {
			continue
		}
		c := &collector{path: d.intentPath}
		if name := in.ID + "-" + in.Slug; path.Base(d.dir) != name {
			c.errorf(in.src.line("id"), "the directory is %s but id and slug make %s", path.Base(d.dir), name)
		}
		for _, other := range byID[in.ID] {
			if other != d {
				c.errorf(in.src.line("id"), "id %s is also used by %s: ids are unique and never reused", in.ID, other.dir)
			}
		}
		for n, dep := range in.DependsOn {
			if !known[dep] {
				c.errorf(in.src.line("dependsOn", strconv.Itoa(n)), "dependsOn[%d]: there is no intent %s", n, dep)
			}
		}
		if in.FastPath != nil && !known[in.FastPath.Parent] {
			c.errorf(in.src.line("fastPath", "parent"), "fastPath.parent: there is no intent %s", in.FastPath.Parent)
		}
		if in.Closed != nil && in.Closed.By != "" && !known[in.Closed.By] {
			c.errorf(in.src.line("closed", "by"), "closed.by: there is no intent %s", in.Closed.By)
		}
		ds = append(ds, c.diags...)
	}
	for _, d := range dirs {
		ds = append(ds, checkPlanAgainstIntent(d)...)
		ds = append(ds, checkHIL(d)...)
	}
	return ds
}

// checkPlanAgainstIntent runs the plan rules that need intent.md.
func checkPlanAgainstIntent(d *intentDir) Diagnostics {
	p := d.plan
	if p == nil {
		return nil
	}
	c := &collector{path: d.planPath}
	if id := d.id(); id != "" && p.Intent != id {
		c.errorf(p.src.line("intent"), "intent: %s, but the directory is intent %s", p.Intent, id)
	}
	in := d.intent
	if in == nil {
		return c.diags
	}
	if h := p.src.h1; h != nil {
		if want := planH1Prefix + in.Title; h.text != want {
			c.errorf(h.line, "the H1 must be %s, repeating the intent's title", quote(want))
		}
	}
	if got := Digest(d.intentData); p.IntentDigest != got {
		c.warnf(p.src.line("intentDigest"), "intentDigest: the plan is stale: intent.md has changed since it was "+
			"planned (now %s)", got)
	}
	outcomes := map[string]bool{}
	for _, id := range in.OutcomeIDs() {
		outcomes[id] = true
	}
	covered := map[string]bool{}
	for n, s := range p.Slices {
		for k, id := range s.Covers {
			covered[id] = true
			if !outcomes[id] {
				c.errorf(p.src.line("slices", strconv.Itoa(n), "covers", strconv.Itoa(k)),
					"slices[%d].covers[%d]: intent.md has no outcome %s", n, k, id)
			}
		}
	}
	for n, id := range in.OutcomeIDs() {
		if !covered[id] {
			c.errorf(p.src.line("slices"), "outcome %s (intent.md line %d) is not covered by any slice", id,
				in.src.line("outcome", strconv.Itoa(n), "id"))
		}
	}
	for n, t := range p.Targets {
		if !slices.Contains(in.Repositories, t.Repo) {
			c.errorf(p.src.line("targets", strconv.Itoa(n), "repo"),
				"targets[%d].repo: %s is not one of the intent's repositories", n, t.Repo)
		}
	}
	return c.diags
}

// checkHIL runs the hil/ rules: numbers match file names and are unique
// across interruptions and gates, each record belongs to this intent, and
// an interruption names a slice of its plan.
func checkHIL(d *intentDir) Diagnostics {
	var ds Diagnostics
	for n, files := range d.hil {
		for _, f := range files[1:] {
			ds = append(ds, Diagnostic{Path: f, Severity: SeverityError,
				Message: fmt.Sprintf("number %03d is also used by %s: interruptions and gates share one sequence", n,
					files[0])})
		}
	}
	for _, g := range d.gates {
		c := &collector{path: g.src.path}
		checkHILHeader(c, d, g.src, g.Number, g.Intent)
		ds = append(ds, c.diags...)
	}
	for _, q := range d.interruptions {
		c := &collector{path: q.src.path}
		checkHILHeader(c, d, q.src, q.Number, q.Intent)
		if slice := q.AskedBy.Slice; slice != "" {
			switch {
			case d.planPath == "":
				c.warnf(q.src.line("askedBy", "slice"), "askedBy.slice: %s, but the intent has no plan.md", slice)
			case d.plan != nil && !slices.ContainsFunc(d.plan.Slices, func(s Slice) bool { return s.ID == slice }):
				c.errorf(q.src.line("askedBy", "slice"), "askedBy.slice: plan.md has no slice %s", slice)
			}
		}
		ds = append(ds, c.diags...)
	}
	return ds
}

// checkHILHeader checks a hil/ record's number against its file name and its
// intent against the directory.
func checkHILHeader(c *collector, d *intentDir, src *source, number int, intent string) {
	m := hilFile.FindStringSubmatch(path.Base(src.path))
	if n, _ := strconv.Atoi(m[1]); number != n {
		c.errorf(src.line("number"), "number: %d, but the file name says %03d", number, n)
	}
	if id := d.id(); id != "" && intent != id {
		c.errorf(src.line("intent"), "intent: %s, but the directory is intent %s", intent, id)
	}
}

// checkGateSubjects checks that each file a gate pins is the one its gate
// decides on in this intent's directory, and warns when that file, read
// from the working tree, no longer has the pinned digest. Lint has no git,
// so the commit itself is not resolved.
func checkGateSubjects(fsys fs.FS, d *intentDir, g *Gate) Diagnostics {
	c := &collector{path: g.src.path}
	want, pinsFile := gateSubjectFiles[g.Gate]
	for n, s := range g.Subject {
		if s.Path == "" {
			continue
		}
		line := g.src.line("subject", strconv.Itoa(n), "path")
		if pinsFile && s.Path != path.Join(d.dir, want) {
			c.errorf(line, "subject[%d].path: %s pins %s, not %s", n, g.Gate, path.Join(d.dir, want), s.Path)
			continue
		}
		if !fs.ValidPath(s.Path) {
			continue
		}
		data, err := fs.ReadFile(fsys, s.Path)
		if err != nil {
			continue // not in the working tree: nothing to compare
		}
		if got := Digest(data); got != s.Digest {
			c.warnf(g.src.line("subject", strconv.Itoa(n), "digest"),
				"subject[%d].digest: %s has changed since the gate pinned it (now %s)", n, s.Path, got)
		}
	}
	return c.diags
}
