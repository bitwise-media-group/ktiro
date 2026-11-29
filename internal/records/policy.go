// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"fmt"
	"slices"
	"strings"
)

// PolicyFile is the tenant's policy, at the intents repository's root.
const PolicyFile = "policy.md"

// policyTitle is policy.md's H1.
const policyTitle = "Policy"

// Impacts are a plan's impact levels, least first, the order impactAtMost
// compares in.
var Impacts = []string{"minimal", "low", "moderate", "high"}

// Policy is the intents repository's policy.md: the tenant's rules for
// every intent. Its fields mirror schemas/records/policy.schema.json, in the
// schema's order, which is also the order [Render] writes them in; the gates
// are written in the schema's gate order.
type Policy struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindPolicy].
	Kind string `yaml:"kind"`
	// Tenant is the Tenant's spec.slug.
	Tenant string `yaml:"tenant"`
	// ValueMetric is the tenant's one value metric.
	ValueMetric ValueMetric `yaml:"valueMetric"`
	// WIP is the most intents in flight in each phase.
	WIP WIPLimits `yaml:"wip"`
	// MergeLane is how many intents merge at once.
	MergeLane int `yaml:"mergeLane"`
	// BugReserve is the share of in-flight slots kept for bugs, 0 to 0.5.
	BugReserve float64 `yaml:"bugReserve"`
	// Gates hold every gate's skip rules.
	Gates PolicyGates `yaml:"gates"`
	// AlwaysPerson are changes a person always decides.
	AlwaysPerson []string `yaml:"alwaysPerson"`
	// Interruptions configures reassignment.
	Interruptions InterruptionPolicy `yaml:"interruptions"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// ValueMetric is the tenant's single value metric.
type ValueMetric struct {
	// Name and Unit name it; every intent's value.amount is in Unit.
	Name string `yaml:"name"`
	Unit string `yaml:"unit"`
	// Definition says what it is.
	Definition string `yaml:"definition"`
	// Source says where the number comes from, and what is estimated.
	Source string `yaml:"source"`
}

// WIPLimits are the most intents in flight per phase.
type WIPLimits struct {
	Defining    int `yaml:"defining"`
	Planning    int `yaml:"planning"`
	Engineering int `yaml:"engineering"`
	Technical   int `yaml:"technical"`
	Business    int `yaml:"business"`
	Operate     int `yaml:"operate"`
}

// PolicyGates hold each gate's skip rules, one field per gate in the
// schema's order.
type PolicyGates struct {
	IntentAccepted   GatePolicy `yaml:"intent-accepted"`
	PlanApproved     GatePolicy `yaml:"plan-approved"`
	ReadyForReview   GatePolicy `yaml:"ready-for-review"`
	TechnicallySound GatePolicy `yaml:"technically-sound"`
	ResultsAccepted  GatePolicy `yaml:"results-accepted"`
	OutcomeConfirmed GatePolicy `yaml:"outcome-confirmed"`
}

// Gate returns the policy of the named gate, or nil for an unknown gate.
func (g *PolicyGates) Gate(name string) *GatePolicy {
	switch name {
	case GateIntentAccepted:
		return &g.IntentAccepted
	case GatePlanApproved:
		return &g.PlanApproved
	case GateReadyForReview:
		return &g.ReadyForReview
	case GateTechnicallySound:
		return &g.TechnicallySound
	case GateResultsAccepted:
		return &g.ResultsAccepted
	case GateOutcomeConfirmed:
		return &g.OutcomeConfirmed
	}
	return nil
}

// gateNames are the gates in the schema's order.
var gateNames = []string{GateIntentAccepted, GatePlanApproved, GateReadyForReview, GateTechnicallySound,
	GateResultsAccepted, GateOutcomeConfirmed}

// GatePolicy is one gate's skip rules; none means a person always decides.
type GatePolicy struct {
	// Skip are named rules, any one of which lets the gate be skipped.
	Skip []SkipRule `yaml:"skip"`
}

// SkipRule is one named rule that lets a gate be skipped.
type SkipRule struct {
	// ID is unique within the gate; a gate cites it as <gate>/<id>.
	ID string `yaml:"id"`
	// When are the conditions, all of which must hold.
	When SkipWhen `yaml:"when"`
}

// SkipWhen is a skip rule's conjunction of conditions. Each set condition
// reads one evidence value, named by [SkipWhen.EvidenceKeys].
type SkipWhen struct {
	PSuccessAtLeast *float64 `yaml:"pSuccessAtLeast,omitempty"`
	ImpactAtMost    string   `yaml:"impactAtMost,omitempty"`
	Kinds           []string `yaml:"kinds,omitempty"`
	FastPath        *bool    `yaml:"fastPath,omitempty"`
	ChecksPassing   *bool    `yaml:"checksPassing,omitempty"`
	VerdictsPass    *bool    `yaml:"verdictsPass,omitempty"`
	OutcomePassing  *bool    `yaml:"outcomePassing,omitempty"`
	FlagRemoved     *bool    `yaml:"flagRemoved,omitempty"`
}

// InterruptionPolicy configures how open interruptions and gates move on.
type InterruptionPolicy struct {
	// ReassignAfter is an ISO 8601 duration.
	ReassignAfter string `yaml:"reassignAfter"`
}

// RecordKind returns [KindPolicy].
func (*Policy) RecordKind() string { return KindPolicy }

// BodyBytes returns the Markdown body.
func (p *Policy) BodyBytes() []byte { return p.Body }

// Rule returns the skip rule a gate cites as "<gate>/<rule>", if present.
func (p *Policy) Rule(cited string) (*SkipRule, bool) {
	gate, id, _ := strings.Cut(cited, "/")
	g := p.Gates.Gate(gate)
	if g == nil {
		return nil, false
	}
	i := slices.IndexFunc(g.Skip, func(r SkipRule) bool { return r.ID == id })
	if i < 0 {
		return nil, false
	}
	return &g.Skip[i], true
}

// evidenceCheck is one condition of a skip rule: the evidence key it reads,
// and the test the evidence value must pass, returning a problem or "".
type evidenceCheck struct {
	key  string
	test func(v any) string
}

// conditions returns the rule's set conditions, keyed by evidence key, in
// the docs' table order.
func (w SkipWhen) conditions() []evidenceCheck {
	var cs []evidenceCheck
	if w.PSuccessAtLeast != nil {
		floor := *w.PSuccessAtLeast
		cs = append(cs, evidenceCheck{"pSuccess", func(v any) string {
			f, ok := number(v)
			switch {
			case !ok:
				return "want a number"
			case f < floor:
				return fmt.Sprintf("%v is below the rule's pSuccessAtLeast %v", f, floor)
			}
			return ""
		}})
	}
	if w.ImpactAtMost != "" {
		ceiling := slices.Index(Impacts, w.ImpactAtMost)
		cs = append(cs, evidenceCheck{"impact", func(v any) string {
			s, _ := v.(string)
			switch i := slices.Index(Impacts, s); {
			case i < 0:
				return fmt.Sprintf("want one of %s", strings.Join(Impacts, ", "))
			case i > ceiling:
				return fmt.Sprintf("%s is above the rule's impactAtMost %s", s, w.ImpactAtMost)
			}
			return ""
		}})
	}
	if w.Kinds != nil {
		cs = append(cs, evidenceCheck{"kind", func(v any) string {
			if s, _ := v.(string); !slices.Contains(w.Kinds, s) {
				return fmt.Sprintf("%v is not one of the rule's kinds %s", v, strings.Join(w.Kinds, ", "))
			}
			return ""
		}})
	}
	for _, b := range []struct {
		key  string
		want *bool
	}{
		{"fastPath", w.FastPath}, {"checksPassing", w.ChecksPassing}, {"verdictsPass", w.VerdictsPass},
		{"outcomePassing", w.OutcomePassing}, {"flagRemoved", w.FlagRemoved},
	} {
		if b.want == nil {
			continue
		}
		want := *b.want
		cs = append(cs, evidenceCheck{b.key, func(v any) string {
			if got, ok := v.(bool); !ok || got != want {
				return fmt.Sprintf("%v, but the rule needs %v", v, want)
			}
			return ""
		}})
	}
	return cs
}

// EvidenceKeys are the decision.evidence keys a gate skipped by this rule
// must record: exactly one per condition.
func (w SkipWhen) EvidenceKeys() []string {
	cs := w.conditions()
	keys := make([]string, len(cs))
	for i, c := range cs {
		keys[i] = c.key
	}
	return keys
}

// number returns v as a float64 when it is a YAML number.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// policyBody is the policy body: an H1 "Policy", then free prose under any
// sections.
var policyBody = bodySpec{
	h1:        equalH1("policy's title", policyTitle),
	h1Want:    "# " + policyTitle,
	freeProse: true,
}

// checkPolicyRules reports duplicate skip rule ids within a gate.
func checkPolicyRules(c *collector, p *Policy) {
	for _, gate := range gateNames {
		seen := map[string]int{}
		for n, r := range p.Gates.Gate(gate).Skip {
			if first, ok := seen[r.ID]; ok {
				c.errorf(p.src.line("gates", gate, "skip", fmt.Sprint(n), "id"),
					"gates.%s.skip[%d].id: %s is already the id of skip[%d]", gate, n, r.ID, first)
				continue
			}
			seen[r.ID] = n
		}
	}
}

// checkGateAgainstPolicy checks an auto-skipped gate against the rule it
// cites: a rule no longer in policy.md is a warning (policy may have changed
// since), and otherwise the evidence must hold exactly the rule's evidence
// keys, with values the rule allows.
func checkGateAgainstPolicy(c *collector, g *Gate, p *Policy) {
	d := g.Decision
	if d == nil || d.Result != ResultAutoSkipped || d.Policy == "" {
		return
	}
	rule, ok := p.Rule(d.Policy)
	if !ok {
		c.warnf(g.src.line("decision", "policy"), "decision.policy: %s is not a rule in %s (it may have changed "+
			"since the gate was decided)", d.Policy, PolicyFile)
		return
	}
	checks := rule.When.conditions()
	want := map[string]bool{}
	for _, chk := range checks {
		want[chk.key] = true
		v, ok := d.Evidence[chk.key]
		if !ok {
			c.errorf(g.src.line("decision", "evidence"), "decision.evidence: %s reads %s, which is missing",
				d.Policy, chk.key)
			continue
		}
		if msg := chk.test(v); msg != "" {
			c.errorf(g.src.line("decision", "evidence", chk.key),
				"decision.evidence.%s: %s, so %s would not skip this gate", chk.key, msg, d.Policy)
		}
	}
	extra := make([]string, 0, len(d.Evidence))
	for k := range d.Evidence {
		if !want[k] {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	for _, k := range extra {
		c.errorf(g.src.line("decision", "evidence", k), "decision.evidence.%s: %s does not read %s: the evidence "+
			"copies exactly the values the rule read (%s)", k, d.Policy, k, strings.Join(rule.When.EvidenceKeys(), ", "))
	}
}
