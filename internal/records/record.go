// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

// API identifiers shared by every record.
const (
	// APIVersion is every record's apiVersion.
	APIVersion = "ktiro.bitwisemedia.uk/v1alpha1"
	// KindIntent is intent.md's kind.
	KindIntent = "Intent"
	// KindPlan is plan.md's kind.
	KindPlan = "Plan"
	// KindInterruption is hil/NNN-interruption.md's kind.
	KindInterruption = "Interruption"
	// KindGate is hil/NNN-gate.md's kind.
	KindGate = "Gate"
	// KindRun is runs/<phase>.md's kind.
	KindRun = "Run"
	// KindPolicy is policy.md's kind.
	KindPolicy = "Policy"
	// KindDeployment is deployments/NNN-<environment>.yaml's kind.
	KindDeployment = "Deployment"
	// KindEvidence is evidence.yaml's kind.
	KindEvidence = "Evidence"
)

// Record is a parsed record: an [*Intent], a [*Plan], an [*Interruption],
// a [*Gate], a [*Run] or a [*Policy], which are Markdown with YAML
// frontmatter, or a [*Deployment] or an [*Evidence], which are pure YAML
// (no fences, no body).
type Record interface {
	// RecordKind returns the record's kind, e.g. [KindIntent].
	RecordKind() string
	// BodyBytes returns the Markdown after the frontmatter, byte for byte.
	BodyBytes() []byte
}

// source is where a record was parsed from, kept so cross-file checks can
// point at the line of the field they concern.
type source struct {
	path     string
	front    *frontmatter
	bodyLine int
	// h1 is the body's H1, or nil when there is none.
	h1 *heading
}

// line returns the file line of the frontmatter field at loc (see
// frontmatter.line), or 0 when the record was not parsed from a file.
func (s *source) line(loc ...string) int {
	if s == nil || s.front == nil {
		return 0
	}
	return s.front.line(loc...)
}

// ErrUnknownKind is reported, wrapped, by [Parse] for a record whose kind is
// not one this package knows.
var ErrUnknownKind = errors.New("unknown record kind")

// Digest returns "sha256:<hex>" of a file's bytes: the form of a plan's
// intentDigest.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Parse parses and validates the record in data, read from path (used only
// to position errors): the frontmatter against its kind's embedded JSON
// Schema, then the body rules. It dispatches on the frontmatter's kind. The
// error, when not nil, is the [Diagnostics] of every error-severity finding;
// use [Check] for the warnings too.
func Parse(path string, data []byte) (Record, error) {
	return parseAs(path, data, "")
}

// ParseIntent is [Parse] for a file that must be an intent.md.
func ParseIntent(path string, data []byte) (*Intent, error) {
	rec, err := parseAs(path, data, KindIntent)
	if err != nil {
		return nil, err
	}
	return rec.(*Intent), nil
}

// ParseInterruption is [Parse] for a file that must be a
// hil/NNN-interruption.md.
func ParseInterruption(path string, data []byte) (*Interruption, error) {
	rec, err := parseAs(path, data, KindInterruption)
	if err != nil {
		return nil, err
	}
	return rec.(*Interruption), nil
}

// ParseGate is [Parse] for a file that must be a hil/NNN-gate.md.
func ParseGate(path string, data []byte) (*Gate, error) {
	rec, err := parseAs(path, data, KindGate)
	if err != nil {
		return nil, err
	}
	return rec.(*Gate), nil
}

// ParseRun is [Parse] for a file that must be a runs/<phase>.md.
func ParseRun(path string, data []byte) (*Run, error) {
	rec, err := parseAs(path, data, KindRun)
	if err != nil {
		return nil, err
	}
	return rec.(*Run), nil
}

// ParsePolicy is [Parse] for a file that must be a policy.md.
func ParsePolicy(path string, data []byte) (*Policy, error) {
	rec, err := parseAs(path, data, KindPolicy)
	if err != nil {
		return nil, err
	}
	return rec.(*Policy), nil
}

// ParseDeployment is [Parse] for a file that must be a
// deployments/NNN-<environment>.yaml.
func ParseDeployment(path string, data []byte) (*Deployment, error) {
	rec, err := parseAs(path, data, KindDeployment)
	if err != nil {
		return nil, err
	}
	return rec.(*Deployment), nil
}

// ParseEvidence is [Parse] for a file that must be an evidence.yaml.
func ParseEvidence(path string, data []byte) (*Evidence, error) {
	rec, err := parseAs(path, data, KindEvidence)
	if err != nil {
		return nil, err
	}
	return rec.(*Evidence), nil
}

// ParsePlan is [Parse] for a file that must be a plan.md.
func ParsePlan(path string, data []byte) (*Plan, error) {
	rec, err := parseAs(path, data, KindPlan)
	if err != nil {
		return nil, err
	}
	return rec.(*Plan), nil
}

func parseAs(path string, data []byte, kind string) (Record, error) {
	rec, ds := check(path, data, kind)
	if errs := ds.Errors(); len(errs) > 0 {
		return nil, errs
	}
	return rec, nil
}

// Check is [Parse] that returns every finding, warnings included, and the
// record whenever its frontmatter is valid, even if the body is not, so a
// caller such as lint can go on to the cross-file checks.
func Check(path string, data []byte) (Record, Diagnostics) {
	return check(path, data, "")
}

// check parses data as a record of kind, or of the kind its frontmatter
// names when kind is empty.
func check(path string, data []byte, want string) (Record, Diagnostics) {
	c := &collector{path: path}
	checkVisible(c, data)
	if pureYAMLKind(want) {
		return checkYAMLRecord(c, path, data, want)
	}
	front, body, bodyLine, err := Split(data)
	if err != nil {
		if want == "" && pureYAMLKind(yamlKindOf(data)) {
			return checkYAMLRecord(c, path, data, "")
		}
		if se, ok := errors.AsType[*SplitError](err); ok {
			c.errorf(se.Line, "%s", se.Reason)
		} else {
			c.errorf(1, "%v", err)
		}
		return nil, c.diags
	}
	f := decodeFrontmatter(c, front)
	if f == nil {
		return nil, c.diags
	}
	src := &source{path: path, front: f, bodyLine: bodyLine}
	kind := want
	if kind == "" {
		kind, _ = field(f.value, "kind").(string)
	}
	var rec Record
	switch kind {
	case KindIntent:
		rec = checkIntent(c, src, body)
	case KindPlan:
		rec = checkPlan(c, src, body)
	case KindInterruption:
		rec = checkInterruption(c, src, body)
	case KindGate:
		rec = checkGate(c, src, body)
	case KindRun:
		rec = checkRun(c, src, body)
	case KindPolicy:
		rec = checkPolicy(c, src, body)
	case KindDeployment, KindEvidence:
		c.errorf(f.line("kind"), "kind: a %s is a pure YAML record, with no --- fences and no body", kind)
	default:
		c.errorf(f.line("kind"), "kind: %v %q: want %s", ErrUnknownKind, kind, strings.Join(Kinds, ", "))
	}
	return finish(c, rec)
}

// Kinds are every record kind this package knows.
var Kinds = []string{KindIntent, KindPlan, KindInterruption, KindGate, KindRun, KindPolicy, KindDeployment,
	KindEvidence}

// pureYAMLKind reports whether kind is a pure YAML record kind.
func pureYAMLKind(kind string) bool { return kind == KindDeployment || kind == KindEvidence }

// yamlKindOf returns the kind of data read as one YAML document, or "".
func yamlKindOf(data []byte) string {
	var head struct {
		Kind string `yaml:"kind"`
	}
	if yaml.Unmarshal(data, &head) != nil {
		return ""
	}
	return head.Kind
}

// checkYAMLRecord parses and validates a pure YAML record of kind, or of
// the kind it names when kind is empty.
func checkYAMLRecord(c *collector, path string, data []byte, kind string) (Record, Diagnostics) {
	f := decodeYAML(c, data, 0, "record")
	if f == nil {
		return nil, c.diags
	}
	src := &source{path: path, front: f}
	if kind == "" {
		kind, _ = field(f.value, "kind").(string)
	}
	var rec Record
	switch kind {
	case KindDeployment:
		if validate(c, f, mustSchemas().deployment) {
			rec = decodeYAMLRecord(c, src, &Deployment{src: src})
		}
	case KindEvidence:
		if validate(c, f, mustSchemas().evidence) {
			if e := decodeYAMLRecord(c, src, &Evidence{src: src}); e != nil {
				checkEvidenceRules(c, e)
				rec = e
			}
		}
	}
	return finish(c, rec)
}

// decodeYAMLRecord decodes src's YAML into rec, reporting a failure on c.
func decodeYAMLRecord[T Record](c *collector, src *source, rec T) T {
	var zero T
	if src.front.root == nil {
		return zero
	}
	if err := src.front.root.Decode(rec); err != nil {
		c.errorf(1, "%v", err)
		return zero
	}
	return rec
}

// finish sorts c's findings and returns rec unless it is nil.
func finish(c *collector, rec Record) (Record, Diagnostics) {
	c.diags.Sort()
	if rec == nil || isNil(rec) {
		return nil, c.diags
	}
	return rec, c.diags
}

// isNil reports whether a Record interface holds a nil pointer.
func isNil(r Record) bool {
	switch v := r.(type) {
	case *Intent:
		return v == nil
	case *Plan:
		return v == nil
	case *Interruption:
		return v == nil
	case *Gate:
		return v == nil
	case *Run:
		return v == nil
	case *Policy:
		return v == nil
	case *Deployment:
		return v == nil
	case *Evidence:
		return v == nil
	}
	return r == nil
}

// field returns the member name of v when v is an object.
func field(v any, name string) any {
	m, _ := v.(map[string]any)
	return m[name]
}

// checkIntent validates an intent's frontmatter and body. It returns nil
// when the frontmatter is invalid.
func checkIntent(c *collector, src *source, body []byte) *Intent {
	valid := validate(c, src.front, mustSchemas().intent)
	title, _ := field(src.front.value, "title").(string)
	src.h1 = checkBody(c, src.bodyLine, body, intentBody(title))
	if !valid {
		return nil
	}
	in := &Intent{Body: body, src: src}
	if err := src.front.root.Decode(in); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkOutcomeIDs(c, in)
	return in
}

// checkOutcomeIDs reports duplicate outcome ids, which the intent schema
// leaves to lint.
func checkOutcomeIDs(c *collector, in *Intent) {
	seen := map[string]int{}
	for n, o := range in.Outcome {
		if first, ok := seen[o.ID]; ok {
			c.errorf(in.src.line("outcome", fmt.Sprint(n), "id"), "outcome[%d].id: %s is already used by outcome[%d]",
				n, o.ID, first)
			continue
		}
		seen[o.ID] = n
	}
}

// checkPlan validates a plan's frontmatter and body. It returns nil when
// the frontmatter is invalid.
func checkPlan(c *collector, src *source, body []byte) *Plan {
	valid := validate(c, src.front, mustSchemas().plan)
	src.h1 = checkBody(c, src.bodyLine, body, planBody)
	if !valid {
		return nil
	}
	p := &Plan{Body: body, src: src}
	if err := src.front.root.Decode(p); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkPlanRules(c, p)
	return p
}

// checkInterruption validates an interruption's frontmatter, the rules the
// schema leaves to lint that need only this file, and its body. It returns
// nil when the frontmatter is invalid.
func checkInterruption(c *collector, src *source, body []byte) *Interruption {
	valid := validate(c, src.front, mustSchemas().interruption)
	header, _ := field(src.front.value, "header").(string)
	src.h1 = checkBody(c, src.bodyLine, body, interruptionBody(header))
	if !valid {
		return nil
	}
	q := &Interruption{Body: body, src: src}
	if err := src.front.root.Decode(q); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkOptions(c, src, q.Options, "options")
	checkAnswer(c, q)
	missing := ""
	if q.Answer == nil && q.Withdrawn == nil {
		missing = "answer or withdrawn"
	}
	checkConversation(c, src, q.Conversation, missing, q.Intent, q.Number)
	return q
}

// checkOptions reports duplicate labels and more than one recommended
// option.
func checkOptions(c *collector, src *source, opts []Option, loc ...string) {
	seen := map[string]int{}
	recommended := -1
	for n, o := range opts {
		at := append(append([]string{}, loc...), fmt.Sprint(n))
		if first, ok := seen[o.Label]; ok {
			c.errorf(src.line(append(at, "label")...), "%s.label: %q is already the label of %s[%d]",
				fieldPath(at), o.Label, fieldPath(loc), first)
		} else {
			seen[o.Label] = n
		}
		if o.Recommended != nil && *o.Recommended {
			if recommended >= 0 {
				c.errorf(src.line(append(at, "recommended")...), "%s.recommended: %s[%d] is already recommended; "+
					"at most one option may be", fieldPath(at), fieldPath(loc), recommended)
			} else {
				recommended = n
			}
		}
	}
}

// checkAnswer reports an answer that the options, allowOther and
// multiSelect do not allow.
func checkAnswer(c *collector, q *Interruption) {
	a := q.Answer
	if a == nil {
		return
	}
	labels := map[string]bool{}
	for _, o := range q.Options {
		labels[o.Label] = true
	}
	for n, choice := range a.Choices {
		if !labels[choice] {
			c.errorf(q.src.line("answer", "choices", fmt.Sprint(n)),
				"answer.choices[%d]: %q is not the label of any option", n, choice)
		}
	}
	if a.Other != "" && !q.OtherAllowed() {
		c.errorf(q.src.line("answer", "other"), "answer.other: free text is not accepted: allowOther is false")
	}
	if len(a.Choices) > 1 && !q.MultiSelectOn() {
		c.errorf(q.src.line("answer", "choices"),
			"answer.choices: %d choices, but multiSelect is false so at most one is allowed", len(a.Choices))
	}
}

// checkGate validates a gate's frontmatter, the rules the schema leaves to
// lint that need only this file, and its body. It returns nil when the
// frontmatter is invalid.
func checkGate(c *collector, src *source, body []byte) *Gate {
	valid := validate(c, src.front, mustSchemas().gate)
	gate, _ := field(src.front.value, "gate").(string)
	if GateTitle(gate) != "" {
		src.h1 = checkBody(c, src.bodyLine, body, gateBody(gate))
	}
	if !valid {
		return nil
	}
	g := &Gate{Body: body, src: src}
	if err := src.front.root.Decode(g); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkGateRules(c, g)
	return g
}

// checkRun validates a run report's frontmatter, the rules the schema
// leaves to lint that need only this file, and its body. It returns nil
// when the frontmatter is invalid.
func checkRun(c *collector, src *source, body []byte) *Run {
	valid := validate(c, src.front, mustSchemas().run)
	phase, _ := field(src.front.value, "phase").(string)
	if RunTitle(phase) != "" {
		src.h1 = checkBody(c, src.bodyLine, body, runBody(phase))
	}
	if !valid {
		return nil
	}
	r := &Run{Body: body, src: src}
	if err := src.front.root.Decode(r); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkRunRules(c, r)
	return r
}

// checkPolicy validates a policy's frontmatter, its unique skip rule ids,
// and its body. It returns nil when the frontmatter is invalid.
func checkPolicy(c *collector, src *source, body []byte) *Policy {
	valid := validate(c, src.front, mustSchemas().policy)
	src.h1 = checkBody(c, src.bodyLine, body, policyBody)
	if !valid {
		return nil
	}
	p := &Policy{Body: body, src: src}
	if err := src.front.root.Decode(p); err != nil {
		c.errorf(1, "%s: %v", src.front.name, err)
		return nil
	}
	checkPolicyRules(c, p)
	return p
}
