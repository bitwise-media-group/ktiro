// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/bitwise-media-group/ktiro/internal/template"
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
	// DeploymentsDir holds an intent's deployments/NNN-<environment>.yaml.
	DeploymentsDir = "deployments"
	// legacyEvidenceDir is the evidence/ directory evidence.yaml replaced.
	legacyEvidenceDir = "evidence"
)

var (
	// intentDirName is <id>-<slug>.
	intentDirName = regexp.MustCompile(`^([0-9]{4,})-([a-z0-9]+(?:-[a-z0-9]+)*)$`)
	// hilFile is hil/NNN-interruption.md or hil/NNN-gate.md; the two share
	// one number sequence.
	hilFile = regexp.MustCompile(`^([0-9]{3,})-(interruption|gate)\.md$`)
	// deploymentFile is deployments/NNN-<environment>.yaml.
	deploymentFile = regexp.MustCompile(`^([0-9]{3,})-([a-z0-9](?:[-a-z0-9]*[a-z0-9])?)\.yaml$`)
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
	runs          []*Run
	// hil maps each NNN to the hil/ files using it.
	hil map[int][]string

	evidencePath string // "" when there is no evidence.yaml
	evidence     *Evidence
	// deploymentFiles maps each well-named deployments/ file to its NNN,
	// and deployments to its record when it parsed.
	deploymentFiles map[string]int
	deployments     map[string]*Deployment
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
	policy, pds, err := readPolicy(fsys)
	if err != nil {
		return nil, err
	}
	ds = append(ds, pds...)
	lds, err := lintTemplateLock(fsys)
	if err != nil {
		return nil, err
	}
	ds = append(ds, lds...)
	ds = append(ds, crossCheck(dirs, policy)...)
	ds.Sort()
	return ds, nil
}

// readPolicy checks the repository's policy.md. A missing policy.md is a
// warning for now, while the intents template still renders a placeholder;
// one that is present must be a valid record. It returns the policy when it
// parsed.
func readPolicy(fsys fs.FS) (*Policy, Diagnostics, error) {
	data, err := fs.ReadFile(fsys, PolicyFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, Diagnostics{warning(PolicyFile, "no policy.md at the repository root: gates cannot be "+
			"checked against the tenant's skip rules")}, nil
	case err != nil:
		return nil, nil, err
	}
	rec, ds := check(PolicyFile, data, KindPolicy)
	p, _ := rec.(*Policy)
	return p, ds, nil
}

// lintTemplateLock checks the repository's .ktiro/template.lock, when it
// has one: an entry rendered from a local directory is a warning, because
// only a published, signed version can be updated through a channel. A
// lock that does not parse is an error.
func lintTemplateLock(fsys fs.FS) (Diagnostics, error) {
	data, err := fs.ReadFile(fsys, template.LockPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	lock, err := template.ParseLock(data)
	if err != nil {
		msg := strings.TrimPrefix(err.Error(), template.LockPath+": ")
		return Diagnostics{{Path: template.LockPath, Severity: SeverityError, Message: msg}}, nil
	}
	var ds Diagnostics
	for _, e := range lock.Templates {
		if strings.HasPrefix(e.Source, "dir:") {
			ds = append(ds, warning(template.LockPath, e.Name+" is rendered from a local directory; move it to a "+
				"published version with ktiro template update --ref oci://…"))
		}
	}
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
	d := &intentDir{dir: dir, hil: map[int][]string{}, deploymentFiles: map[string]int{},
		deployments: map[string]*Deployment{}}
	c := &collector{path: dir}
	if m := intentDirName.FindStringSubmatch(path.Base(dir)); m != nil {
		d.nameID = m[1]
	} else {
		c.errorf(0, "the directory name must be <id>-<slug>, e.g. 0001-export-invoices")
	}
	hilFiles, runFiles, ds, err := listIntentDir(fsys, d)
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
	rds, err := readDelivery(fsys, d, runFiles)
	if err != nil {
		return nil, nil, err
	}
	ds = append(ds, rds...)
	return d, append(ds, c.diags...), nil
}

// readDelivery parses an intent's deployments, evidence.yaml and run
// reports, and runs the checks between them.
func readDelivery(fsys fs.FS, d *intentDir, runFiles []string) (Diagnostics, error) {
	var ds Diagnostics
	for _, p := range slices.Sorted(maps.Keys(d.deploymentFiles)) {
		rec, rds, err := checkFile(fsys, p, KindDeployment)
		if err != nil {
			return nil, err
		}
		ds = append(ds, rds...)
		if rec != nil {
			d.deployments[p] = rec.(*Deployment)
		}
	}
	if d.evidencePath != "" {
		rec, eds, err := checkFile(fsys, d.evidencePath, KindEvidence)
		if err != nil {
			return nil, err
		}
		ds = append(ds, eds...)
		if rec != nil {
			d.evidence = rec.(*Evidence)
		}
	}
	for _, p := range runFiles {
		rec, rds, err := checkFile(fsys, p, KindRun)
		if err != nil {
			return nil, err
		}
		ds = append(ds, rds...)
		if rec != nil {
			r := rec.(*Run)
			d.runs = append(d.runs, r)
			ds = append(ds, checkRunProduced(fsys, d, r)...)
		}
	}
	ds = append(ds, checkDeployments(d)...)
	ds = append(ds, checkEvidence(fsys, d)...)
	for _, r := range d.runs {
		ds = append(ds, checkRunPins(fsys, d, r)...)
	}
	return ds, nil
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
// the hil/ and runs/ records to parse.
func listIntentDir(fsys fs.FS, d *intentDir) (hilFiles, runFiles []string, ds Diagnostics, err error) {
	entries, err := fs.ReadDir(fsys, d.dir)
	if err != nil {
		return nil, nil, nil, err
	}
	const holds = "an intent holds intent.md, plan.md, evidence.yaml, hil/, runs/ and deployments/"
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
			runFiles, wds, err = readRuns(fsys, p)
		case e.Name() == EvidenceFile && !e.IsDir():
			d.evidencePath = p
		case e.Name() == DeploymentsDir && e.IsDir():
			wds, err = readDeployments(fsys, p, d)
		case e.Name() == legacyEvidenceDir && e.IsDir():
			wds, err = legacyEvidence(fsys, p)
		case e.IsDir():
			wds = Diagnostics{warning(p, "unknown directory: "+holds)}
		default:
			wds = Diagnostics{warning(p, "unknown file: "+holds)}
		}
		if err != nil {
			return nil, nil, nil, err
		}
		ds = append(ds, wds...)
	}
	return hilFiles, runFiles, ds, nil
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

// readRuns returns the runs/<phase>.md reports to parse. Anything else in
// runs/ is an error: one report per phase, named for it.
func readRuns(fsys fs.FS, dir string) ([]string, Diagnostics, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, nil, err
	}
	var files []string
	var ds Diagnostics
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		phase, isMD := strings.CutSuffix(e.Name(), ".md")
		switch {
		case ignorable(e.Name()):
		case !e.IsDir() && isMD && RunTitle(phase) != "":
			files = append(files, p)
		default:
			ds = append(ds, Diagnostic{Path: p, Severity: SeverityError,
				Message: "runs/ holds only <phase>.md reports, one of " + strings.Join(Phases, ", ")})
		}
	}
	return files, ds, nil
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
// other intents, each plan, hil/ record and run against its intent, and
// auto-skipped gates against policy (nil when policy.md is missing or
// invalid, which skips that check).
func crossCheck(dirs []*intentDir, policy *Policy) Diagnostics {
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
		for _, r := range d.runs {
			ds = append(ds, checkRunAgainstIntent(d, r, known)...)
		}
		if policy != nil {
			for _, g := range d.gates {
				c := &collector{path: g.src.path}
				checkGateAgainstPolicy(c, g, policy)
				ds = append(ds, c.diags...)
			}
		}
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

// checkRunProduced checks a defining or planning run's produced file: inside
// this intent's directory it is intent.md or plan.md respectively, and a
// copy in the working tree whose digest differs is a warning.
func checkRunProduced(fsys fs.FS, d *intentDir, r *Run) Diagnostics {
	p := r.Produced
	if p == nil {
		return nil
	}
	c := &collector{path: r.src.path}
	if strings.HasPrefix(p.Path, d.dir+"/") {
		want := map[string]string{PhaseDefining: IntentFile, PhasePlanning: PlanFile}[r.Phase]
		if want != "" && p.Path != path.Join(d.dir, want) {
			c.errorf(r.src.line("produced", "path"), "produced.path: the %s run produces %s, not %s", r.Phase,
				path.Join(d.dir, want), p.Path)
			return c.diags
		}
	}
	if !fs.ValidPath(p.Path) {
		return c.diags
	}
	if data, err := fs.ReadFile(fsys, p.Path); err == nil {
		if got := Digest(data); got != p.Digest {
			c.warnf(r.src.line("produced", "digest"),
				"produced.digest: %s has changed since the run produced it (now %s)", p.Path, got)
		}
	}
	return c.diags
}

// checkRunAgainstIntent runs the run rules that need the rest of the
// repository: the run belongs to this intent and is named for its phase,
// grades outcomes of intent.md (all of them in technical and operate),
// reports the plan's slices (all of them in engineering), and names
// interruptions and intents that exist.
func checkRunAgainstIntent(d *intentDir, r *Run, known map[string]bool) Diagnostics {
	c := &collector{path: r.src.path}
	if id := d.id(); id != "" && r.Intent != id {
		c.errorf(r.src.line("intent"), "intent: %s, but the directory is intent %s", r.Intent, id)
	}
	if file := strings.TrimSuffix(path.Base(r.src.path), ".md"); r.Phase != file {
		c.errorf(r.src.line("phase"), "phase: %s, but the file is runs/%s.md", r.Phase, file)
	}
	checkRunOutcome(c, d, r)
	checkRunSlices(c, d, r)
	for n, p := range r.ADRProposals {
		if p.Interruption != nil && !d.hasInterruption(*p.Interruption) {
			c.errorf(r.src.line("adrProposals", strconv.Itoa(n), "interruption"),
				"adrProposals[%d].interruption: hil/ has no interruption %03d", n, *p.Interruption)
		}
	}
	if f := r.FlagRemoval; f != nil && !known[f.Intent] {
		c.errorf(r.src.line("flagRemoval", "intent"), "flagRemoval.intent: there is no intent %s", f.Intent)
	}
	return c.diags
}

// hasInterruption reports whether hil/ holds an interruption numbered n.
func (d *intentDir) hasInterruption(n int) bool {
	return slices.ContainsFunc(d.hil[n], func(p string) bool { return hilKind(p) == KindInterruption })
}

// checkRunOutcome checks a run's grades against intent.md's rubric. A
// technical run grades every criterion, and so does operate's final
// grading: a criterion left ungraded there is never graded, so it is an
// error too, not a warning.
func checkRunOutcome(c *collector, d *intentDir, r *Run) {
	if d.intent == nil || len(r.Outcome) == 0 {
		return
	}
	rubric := map[string]bool{}
	for _, id := range d.intent.OutcomeIDs() {
		rubric[id] = true
	}
	graded := map[string]bool{}
	for n, o := range r.Outcome {
		graded[o.ID] = true
		if !rubric[o.ID] {
			c.errorf(r.src.line("outcome", strconv.Itoa(n), "id"), "outcome[%d].id: intent.md has no outcome %s", n, o.ID)
		}
	}
	if r.Phase != PhaseTechnical && r.Phase != PhaseOperate {
		return
	}
	for _, id := range d.intent.OutcomeIDs() {
		if !graded[id] {
			c.errorf(r.src.line("outcome"), "outcome: the %s run grades every criterion, and %s is not graded", r.Phase, id)
		}
	}
}

// checkRunSlices checks an engineering run's slices against plan.md.
func checkRunSlices(c *collector, d *intentDir, r *Run) {
	if len(r.Slices) == 0 {
		return
	}
	switch {
	case d.planPath == "":
		c.warnf(r.src.line("slices"), "slices: the intent has no plan.md to check them against")
		return
	case d.plan == nil:
		return // plan.md does not parse: its own findings say why
	}
	planned := map[string]bool{}
	for _, s := range d.plan.Slices {
		planned[s.ID] = true
	}
	reported := map[string]bool{}
	for n, s := range r.Slices {
		reported[s.ID] = true
		if !planned[s.ID] {
			c.errorf(r.src.line("slices", strconv.Itoa(n), "id"), "slices[%d].id: plan.md has no slice %s", n, s.ID)
		}
	}
	if r.Phase != PhaseEngineering {
		return
	}
	for _, s := range d.plan.Slices {
		if !reported[s.ID] {
			c.errorf(r.src.line("slices"), "slices: an engineering run reports every plan slice, and %s is missing", s.ID)
			reported[s.ID] = true
		}
	}
}

// readDeployments records deployments/'s NNN-<environment>.yaml files on d.
// Anything else in deployments/ is an error.
func readDeployments(fsys fs.FS, dir string, d *intentDir) (Diagnostics, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var ds Diagnostics
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		m := deploymentFile.FindStringSubmatch(e.Name())
		switch {
		case ignorable(e.Name()):
		case e.IsDir() || m == nil:
			ds = append(ds, Diagnostic{Path: p, Severity: SeverityError,
				Message: "deployments/ holds only NNN-<environment>.yaml deployment records"})
		default:
			n, _ := strconv.Atoi(m[1])
			d.deploymentFiles[p] = n
		}
	}
	return ds, nil
}

// legacyEvidence reports everything under the evidence/ directory that
// evidence.yaml replaced.
func legacyEvidence(fsys fs.FS, dir string) (Diagnostics, error) {
	var ds Diagnostics
	err := fs.WalkDir(fsys, dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			ds = append(ds, Diagnostic{Path: p, Severity: SeverityError, Message: "evidence/ is no longer used: " +
				"evidence is recorded in evidence.yaml, and its blobs live outside git"})
		}
		return nil
	})
	if err == nil && len(ds) == 0 {
		ds = Diagnostics{{Path: dir, Severity: SeverityError,
			Message: "evidence/ is no longer used: evidence is recorded in evidence.yaml"}}
	}
	return ds, err
}

// checkPinned warns when the working tree's copy of a pinned file no longer
// has the pinned digest. A file not in the working tree is not compared.
func checkPinned(fsys fs.FS, c *collector, line int, field, p, digest string) {
	if !fs.ValidPath(p) {
		return
	}
	data, err := fs.ReadFile(fsys, p)
	if err != nil {
		return
	}
	if got := Digest(data); got != digest {
		c.warnf(line, "%s: %s has changed since it was pinned (now %s)", field, p, got)
	}
}

// checkDeployments runs the deployments/ rules: each record belongs to
// this intent and matches its file name, numbers are unique, a rollback
// reverts an earlier deployment, and the flag is the plan's.
func checkDeployments(d *intentDir) Diagnostics {
	var ds Diagnostics
	byNumber := map[int][]string{}
	for _, p := range slices.Sorted(maps.Keys(d.deploymentFiles)) {
		n := d.deploymentFiles[p]
		byNumber[n] = append(byNumber[n], p)
	}
	for n, files := range byNumber {
		for _, f := range files[1:] {
			ds = append(ds, Diagnostic{Path: f, Severity: SeverityError,
				Message: fmt.Sprintf("number %03d is also used by %s: deployment numbers are unique", n, files[0])})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(d.deployments)) {
		dep := d.deployments[p]
		c := &collector{path: p}
		m := deploymentFile.FindStringSubmatch(path.Base(p))
		if n, _ := strconv.Atoi(m[1]); dep.Number != n {
			c.errorf(dep.src.line("number"), "number: %d, but the file name says %03d", dep.Number, n)
		}
		if dep.Environment != m[2] {
			c.errorf(dep.src.line("environment"), "environment: %s, but the file name says %s", dep.Environment, m[2])
		}
		if id := d.id(); id != "" && dep.Intent != id {
			c.errorf(dep.src.line("intent"), "intent: %s, but the directory is intent %s", dep.Intent, id)
		}
		if rb := dep.RollsBack; rb != nil {
			switch {
			case *rb >= dep.Number:
				c.errorf(dep.src.line("rollsBack"), "rollsBack: %d is not an earlier deployment than %d", *rb, dep.Number)
			case len(byNumber[*rb]) == 0:
				c.errorf(dep.src.line("rollsBack"), "rollsBack: this intent has no deployment %03d", *rb)
			}
		}
		if f := dep.Flag; f != nil && d.plan != nil && d.plan.Rollout != nil && f.Name != d.plan.Rollout.Flag {
			c.warnf(dep.src.line("flag", "name"), "flag.name: %s, but plan.md rolls out behind %s", f.Name,
				d.plan.Rollout.Flag)
		}
		ds = append(ds, c.diags...)
	}
	return ds
}

// checkEvidence runs the evidence.yaml rules that need the rest of the
// directory: the intent, the outcomes covered, and the pinned deployment.
func checkEvidence(fsys fs.FS, d *intentDir) Diagnostics {
	e := d.evidence
	if e == nil {
		return nil
	}
	c := &collector{path: d.evidencePath}
	if id := d.id(); id != "" && e.Intent != id {
		c.errorf(e.src.line("intent"), "intent: %s, but the directory is intent %s", e.Intent, id)
	}
	if d.intent != nil {
		rubric := d.intent.OutcomeIDs()
		for n, it := range e.Items {
			for k, id := range it.Covers {
				if !slices.Contains(rubric, id) {
					c.errorf(e.src.line("items", strconv.Itoa(n), "covers", strconv.Itoa(k)),
						"items[%d].covers[%d]: intent.md has no outcome %s", n, k, id)
				}
			}
		}
	}
	line := e.src.line("deployment", "path")
	if _, ok := d.deploymentFiles[e.Deployment.Path]; !ok {
		c.errorf(line, "deployment.path: %s is not one of this intent's deployments (%s/%s/NNN-<environment>.yaml)",
			e.Deployment.Path, d.dir, DeploymentsDir)
	} else {
		checkPinned(fsys, c, e.src.line("deployment", "digest"), "deployment.digest", e.Deployment.Path,
			e.Deployment.Digest)
	}
	return c.diags
}

// checkRunPins checks the files a business or operate run pins: a business
// run's dark deployment and this intent's evidence.yaml, and an operate
// run's ramp and rollback deployments in ascending order.
func checkRunPins(fsys fs.FS, d *intentDir, r *Run) Diagnostics {
	c := &collector{path: r.src.path}
	if p := r.Deployment; p != nil {
		checkRunDeployment(fsys, c, d, r, p, []string{"deployment"}, StrategyDark)
	}
	if p := r.Evidence; p != nil {
		if want := path.Join(d.dir, EvidenceFile); p.Path != want {
			c.errorf(r.src.line("evidence", "path"), "evidence.path: the business run pins %s, not %s", want, p.Path)
		} else {
			checkPinned(fsys, c, r.src.line("evidence", "digest"), "evidence.digest", p.Path, p.Digest)
		}
	}
	last := 0
	for n, p := range r.Deployments {
		loc := []string{"deployments", strconv.Itoa(n)}
		if !checkRunDeployment(fsys, c, d, r, &p, loc, StrategyRamp, StrategyRollback) {
			continue
		}
		num := d.deploymentFiles[p.Path]
		if num <= last {
			c.errorf(r.src.line(append(loc, "path")...), "deployments[%d]: %s is out of order: deployments are "+
				"listed by ascending number", n, p.Path)
		}
		last = max(last, num)
	}
	return c.diags
}

// checkRunDeployment checks one deployment a run pins: it is one of this
// intent's, with one of the strategies, and the working-tree copy still has
// the pinned digest. It reports whether the path is a deployment.
func checkRunDeployment(fsys fs.FS, c *collector, d *intentDir, r *Run, p *PinnedPath, loc []string,
	strategies ...string) bool {
	name := fieldPath(loc)
	if _, ok := d.deploymentFiles[p.Path]; !ok {
		c.errorf(r.src.line(append(loc, "path")...), "%s.path: %s is not one of this intent's deployments", name,
			p.Path)
		return false
	}
	if dep := d.deployments[p.Path]; dep != nil && !slices.Contains(strategies, dep.Strategy) {
		c.errorf(r.src.line(append(loc, "path")...), "%s.path: %s is a %s deployment, but the %s run pins a %s one",
			name, p.Path, dep.Strategy, r.Phase, strings.Join(strategies, " or "))
	}
	checkPinned(fsys, c, r.src.line(append(loc, "digest")...), name+".digest", p.Path, p.Digest)
	return true
}
