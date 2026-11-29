// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"fmt"
	"strings"
)

// Plan is intents/<id>-<slug>/plan.md: the planner's decomposition of one
// intent into slices. Its fields mirror schemas/records/plan.schema.json, in
// the schema's order, which is also the order [Render] writes them in.
type Plan struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindPlan].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent planned; it matches the directory.
	Intent string `yaml:"intent"`
	// Revision starts at 1 and is incremented on every replan.
	Revision int `yaml:"revision"`
	// IntentDigest is the [Digest] of the intent.md bytes planned against.
	IntentDigest string `yaml:"intentDigest"`
	// Author is the planner agent or a person.
	Author PlanAuthor `yaml:"author"`
	// Targets are the repositories the intent touches, one each.
	Targets []Target `yaml:"targets"`
	// Slices are the units an orchestrator hands to sub-agents.
	Slices []Slice `yaml:"slices"`
	// MergeOrder is the merge set's order across repositories.
	MergeOrder []string `yaml:"mergeOrder,omitempty"`
	// Rollout says how the change ships dark.
	Rollout *Rollout `yaml:"rollout,omitempty"`
	// Assessment is the planner's claim the gate policy reads.
	Assessment Assessment `yaml:"assessment"`
	// ADRChanges are proposed changes to existing ADRs.
	ADRChanges []ADRChange `yaml:"adrChanges,omitempty"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// PlanAuthor is exactly one of the planner agent or a person.
type PlanAuthor struct {
	// Agent is "planner" when the planner wrote the plan.
	Agent string `yaml:"agent,omitempty"`
	// Subject is the subject id of the person who wrote it.
	Subject string `yaml:"subject,omitempty"`
}

// Target is one repository a plan changes, and the commit planned against.
type Target struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Base is the commit planned against.
	Base string `yaml:"base"`
}

// Slice is one unit of work one sub-agent owns.
type Slice struct {
	// ID is unique within the plan: S1, S2, ...
	ID string `yaml:"id"`
	// Repo is one of the plan's targets.
	Repo string `yaml:"repo"`
	// Summary says what the slice does.
	Summary string `yaml:"summary"`
	// Changes are predicted paths or globs, not an enforced write scope.
	Changes []string `yaml:"changes,omitempty"`
	// Turns is the estimated number of agent turns.
	Turns int `yaml:"turns"`
	// DependsOn are slice ids this slice waits on.
	DependsOn []string `yaml:"dependsOn,omitempty"`
	// Covers are the intent's outcome ids this slice delivers.
	Covers []string `yaml:"covers"`
}

// Rollout says how a change ships dark.
type Rollout struct {
	// Flag is the feature flag's key.
	Flag string `yaml:"flag"`
}

// Assessment is the planner's claim about a plan.
type Assessment struct {
	// PSuccess is the estimated probability of success, 0 to 1.
	PSuccess float64 `yaml:"pSuccess"`
	// Impact is minimal, low, moderate or high.
	Impact string `yaml:"impact"`
	// Reason justifies it.
	Reason string `yaml:"reason"`
}

// ADRChange is a proposed change to an existing ADR.
type ADRChange struct {
	// ADR is owner/repo:path of the ADR.
	ADR string `yaml:"adr"`
	// Summary describes the change.
	Summary string `yaml:"summary"`
}

// RecordKind returns [KindPlan].
func (*Plan) RecordKind() string { return KindPlan }

// BodyBytes returns the Markdown body.
func (p *Plan) BodyBytes() []byte { return p.Body }

// checkPlanRules reports what the plan schema leaves to lint and needs only
// plan.md: unique slice ids, dependsOn naming existing slices without a
// cycle, slice repos among the targets, one target per repository, and a
// mergeOrder drawn from the targets.
func checkPlanRules(c *collector, p *Plan) {
	slices := map[string]int{}
	for n, s := range p.Slices {
		if first, ok := slices[s.ID]; ok {
			c.errorf(p.src.line("slices", fmt.Sprint(n), "id"), "slices[%d].id: %s is already the id of slices[%d]",
				n, s.ID, first)
			continue
		}
		slices[s.ID] = n
	}
	targets := map[string]int{}
	for n, t := range p.Targets {
		if first, ok := targets[t.Repo]; ok {
			c.errorf(p.src.line("targets", fmt.Sprint(n), "repo"),
				"targets[%d].repo: %s is already targets[%d]: one target per repository", n, t.Repo, first)
			continue
		}
		targets[t.Repo] = n
	}
	for n, s := range p.Slices {
		if _, ok := targets[s.Repo]; !ok {
			c.errorf(p.src.line("slices", fmt.Sprint(n), "repo"), "slices[%d].repo: %s is not one of the targets",
				n, s.Repo)
		}
		for d, dep := range s.DependsOn {
			if _, ok := slices[dep]; !ok {
				c.errorf(p.src.line("slices", fmt.Sprint(n), "dependsOn", fmt.Sprint(d)),
					"slices[%d].dependsOn[%d]: there is no slice %s", n, d, dep)
			}
		}
	}
	for _, cycle := range sliceCycles(p.Slices) {
		first := slices[cycle[0]]
		c.errorf(p.src.line("slices", fmt.Sprint(first), "dependsOn"), "slice dependsOn cycle: %s",
			strings.Join(append(cycle, cycle[0]), " → "))
	}
	for n, repo := range p.MergeOrder {
		if _, ok := targets[repo]; !ok {
			c.errorf(p.src.line("mergeOrder", fmt.Sprint(n)), "mergeOrder[%d]: %s is not one of the targets", n, repo)
		}
	}
	if len(targets) > 1 && len(p.MergeOrder) == 0 {
		c.warnf(p.src.line("targets"), "targets: %d repositories but no mergeOrder: the merge lane needs their order",
			len(targets))
	}
}

// sliceCycles returns each dependency cycle among the slices once, as the
// slice ids along it starting from the earliest slice in file order.
func sliceCycles(ss []Slice) [][]string {
	order := map[string]int{}
	deps := map[string][]string{}
	for n, s := range ss {
		if _, dup := order[s.ID]; dup {
			continue
		}
		order[s.ID] = n
		deps[s.ID] = s.DependsOn
	}
	const (
		unseen = iota
		onStack
		done
	)
	state := map[string]int{}
	var stack []string
	var cycles [][]string
	seen := map[string]bool{}
	var visit func(id string)
	visit = func(id string) {
		state[id] = onStack
		stack = append(stack, id)
		for _, dep := range deps[id] {
			if _, ok := order[dep]; !ok {
				continue
			}
			switch state[dep] {
			case unseen:
				visit(dep)
			case onStack:
				i := len(stack) - 1
				for stack[i] != dep {
					i--
				}
				cycle := rotateToEarliest(stack[i:], order)
				if key := strings.Join(cycle, ","); !seen[key] {
					seen[key] = true
					cycles = append(cycles, cycle)
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = done
	}
	for _, s := range ss {
		if state[s.ID] == unseen {
			visit(s.ID)
		}
	}
	return cycles
}

// rotateToEarliest rotates a cycle to start at its earliest slice.
func rotateToEarliest(cycle []string, order map[string]int) []string {
	start := 0
	for i, id := range cycle {
		if order[id] < order[cycle[start]] {
			start = i
		}
	}
	return append(append([]string{}, cycle[start:]...), cycle[:start]...)
}
