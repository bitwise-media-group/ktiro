// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

// Intent is intents/<id>-<slug>/intent.md: the request and its definition.
// Its fields mirror schemas/records/intent.schema.json, in the schema's
// order, which is also the order [Render] writes them in. Optional fields
// are nil or empty when absent.
type Intent struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindIntent].
	Kind string `yaml:"kind"`
	// ID is tenant-unique, at least four digits, and never reused.
	ID string `yaml:"id"`
	// Slug is the kebab-case name; the directory is <id>-<slug>.
	Slug string `yaml:"slug"`
	// Title is imperative and one line; the body's H1 repeats it.
	Title string `yaml:"title"`
	// Product is one of the Tenant's spec.products.
	Product string `yaml:"product"`
	// Author is the subject id of the person who asked for it.
	Author string `yaml:"author"`
	// Contributors are further subject ids.
	Contributors []string `yaml:"contributors,omitempty"`
	// Origin is set when an agent raised the intent.
	Origin *Origin `yaml:"origin,omitempty"`
	// Repositories are owner/name on the tenant's forge. Required once the
	// intent is defined.
	Repositories []string `yaml:"repositories,omitempty"`
	// DependsOn are the ids of intents this one waits on.
	DependsOn []string `yaml:"dependsOn,omitempty"`
	// FastPath marks an intent with no functional change.
	FastPath *FastPath `yaml:"fastPath,omitempty"`
	// Milestone is an optional roadmap grouping, e.g. M5.
	Milestone string `yaml:"milestone,omitempty"`
	// Tags are DNS labels.
	Tags []string `yaml:"tags,omitempty"`
	// Classification is set by agents. Required once defined.
	Classification *Classification `yaml:"classification,omitempty"`
	// Importance is set by people: low, normal or high. Required once
	// defined.
	Importance string `yaml:"importance,omitempty"`
	// Value is the estimate in the tenant's value metric. Required once
	// defined.
	Value *Value `yaml:"value,omitempty"`
	// Sizing is the definer's estimate. Required once defined.
	Sizing *Sizing `yaml:"sizing,omitempty"`
	// Outcome is the gradable rubric of what done means. Required once
	// defined.
	Outcome []Outcome `yaml:"outcome,omitempty"`
	// Closed records a terminal decision to stop.
	Closed *Closed `yaml:"closed,omitempty"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// Origin says which agent raised an intent, and from what signal.
type Origin struct {
	// Agent is one of the nine agent ids.
	Agent string `yaml:"agent"`
	// Finding is the scanner signal a security intent was raised from.
	Finding *Finding `yaml:"finding,omitempty"`
}

// Finding is the scanner signal behind a security intent.
type Finding struct {
	// Source is github-code-scanning, wiz, google-scc or generic.
	Source string `yaml:"source"`
	// ID is the finding's id at its source.
	ID string `yaml:"id"`
	// Rule is the rule that raised it.
	Rule string `yaml:"rule"`
	// Advisory is an optional advisory id.
	Advisory string `yaml:"advisory,omitempty"`
}

// FastPath marks an intent that skips business review.
type FastPath struct {
	// Parent is the intent this one follows from.
	Parent string `yaml:"parent"`
	// Reason says why there is no functional change.
	Reason string `yaml:"reason"`
}

// Classification is an agent's classification of an intent.
type Classification struct {
	// Kind is security, data-integrity, feature or bug.
	Kind string `yaml:"kind"`
	// Reason justifies it.
	Reason string `yaml:"reason"`
}

// Value is an estimate in the tenant's single value metric.
type Value struct {
	// Amount is in the unit policy.md declares.
	Amount float64 `yaml:"amount"`
	// Basis says where the estimate comes from.
	Basis string `yaml:"basis"`
	// Confidence is between 0 and 1.
	Confidence float64 `yaml:"confidence"`
}

// Sizing is the definer's estimate of an intent's size.
type Sizing struct {
	// Turns is the estimated number of agent turns.
	Turns int `yaml:"turns"`
	// ContextFit is the share of one orchestrator context window needed.
	ContextFit float64 `yaml:"contextFit"`
}

// Outcome is one gradable criterion of an intent's rubric.
type Outcome struct {
	// ID is stable and unique within the intent: O1, O2, ...
	ID string `yaml:"id"`
	// Text states the criterion.
	Text string `yaml:"text"`
	// Check is how it is graded: grader, tests, canary, benchmark or human.
	Check string `yaml:"check"`
}

// Closed is a terminal decision to stop work on an intent.
type Closed struct {
	// State is dropped or superseded.
	State string `yaml:"state"`
	// By is the superseding intent's id; required when superseded.
	By string `yaml:"by,omitempty"`
	// Reason says why.
	Reason string `yaml:"reason"`
}

// RecordKind returns [KindIntent].
func (*Intent) RecordKind() string { return KindIntent }

// BodyBytes returns the Markdown body.
func (i *Intent) BodyBytes() []byte { return i.Body }

// OutcomeIDs returns the rubric's outcome ids in order.
func (i *Intent) OutcomeIDs() []string {
	ids := make([]string, len(i.Outcome))
	for n, o := range i.Outcome {
		ids[n] = o.ID
	}
	return ids
}
