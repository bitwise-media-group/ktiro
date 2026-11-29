// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"fmt"
	"regexp"
	"strings"
)

// The lifecycle phases, each with one runs/<phase>.md report.
const (
	PhaseDefining    = "defining"
	PhasePlanning    = "planning"
	PhaseEngineering = "engineering"
	PhaseTechnical   = "technical"
	PhaseBusiness    = "business"
	PhaseOperate     = "operate"
)

// Phases are the lifecycle phases in order.
var Phases = []string{PhaseDefining, PhasePlanning, PhaseEngineering, PhaseTechnical, PhaseBusiness, PhaseOperate}

// RunTitle returns a phase's run report H1, e.g. "Technical run", or "" for
// an unknown phase.
func RunTitle(phase string) string {
	for _, p := range Phases {
		if p == phase {
			return strings.ToUpper(p[:1]) + p[1:] + " run"
		}
	}
	return ""
}

// Run is intents/<id>-<slug>/runs/<phase>.md: the report of an agent's work
// in one phase. Its fields mirror schemas/records/run.schema.json, in the
// schema's order, which is also the order [Render] writes them in. Each
// phase fills its own blocks: Produced (defining, planning), Slices
// (engineering), Verdicts, Outcome, ADRs and ADRProposals (technical),
// Deployment and Evidence (business), and Exposure, Metrics, Outcome,
// ValueObserved, FlagRemoval and Deployments (operate).
type Run struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindRun].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent; it matches the directory.
	Intent string `yaml:"intent"`
	// Phase matches the file name, e.g. [PhaseTechnical].
	Phase string `yaml:"phase"`
	// Attempt starts at 1 and is incremented each time the phase runs again.
	Attempt int `yaml:"attempt"`
	// Agent is the agent that ran the phase.
	Agent string `yaml:"agent"`
	// Result is succeeded, failed or abandoned.
	Result string `yaml:"result"`
	// Reason says why the run did not succeed.
	Reason string `yaml:"reason,omitempty"`
	// Usage is the run's totals.
	Usage Usage `yaml:"usage"`
	// Sessions point at archived session transcripts (ADR 0008).
	Sessions []SessionRef `yaml:"sessions,omitempty"`
	// Produced is the intent.md or plan.md a defining or planning run wrote.
	Produced *PinnedFile `yaml:"produced,omitempty"`
	// Slices is what became of every plan slice in an engineering run.
	Slices []SliceRun `yaml:"slices,omitempty"`
	// Verdicts are a technical run's code and security reviews.
	Verdicts *Verdicts `yaml:"verdicts,omitempty"`
	// Outcome grades intent.md's rubric (technical and operate).
	Outcome []OutcomeGrade `yaml:"outcome,omitempty"`
	// ADRs are how the change sits with the ADRs in scope (technical).
	ADRs []ADRCheck `yaml:"adrs,omitempty"`
	// ADRProposals are net-new ADRs the change implies (technical).
	ADRProposals []ADRProposal `yaml:"adrProposals,omitempty"`
	// Evidence pins a business run's evidence.yaml.
	Evidence *PinnedPath `yaml:"evidence,omitempty"`
	// Exposure is an operate run's flag ramp.
	Exposure *Exposure `yaml:"exposure,omitempty"`
	// Metrics compare an operate run's exposed cohort with control.
	Metrics []Metric `yaml:"metrics,omitempty"`
	// ValueObserved is the value metric measured in operate.
	ValueObserved *float64 `yaml:"valueObserved,omitempty"`
	// FlagRemoval names the fast-path intent that removes the flag.
	FlagRemoval *FlagRemoval `yaml:"flagRemoval,omitempty"`
	// Deployment pins the dark deployment a business run reviewed.
	Deployment *PinnedPath `yaml:"deployment,omitempty"`
	// Deployments pin an operate run's ramp and rollback deployments, in
	// order.
	Deployments []PinnedPath `yaml:"deployments,omitempty"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// Usage is a run's totals; per-call detail stays in PostgreSQL.
type Usage struct {
	// Turns is the number of agent turns.
	Turns int `yaml:"turns"`
	// Tokens counts model tokens.
	Tokens Tokens `yaml:"tokens"`
	// CostUSD is the cost in US dollars.
	CostUSD float64 `yaml:"costUsd"`
	// Interruptions counts the stops for a person.
	Interruptions int `yaml:"interruptions"`
	// HoursBlocked is how long the run waited on people.
	HoursBlocked float64 `yaml:"hoursBlocked"`
}

// Tokens counts a run's model tokens.
type Tokens struct {
	// Input and Output are always counted.
	Input  int `yaml:"input"`
	Output int `yaml:"output"`
	// CacheRead and CacheWrite are counted where the provider reports them.
	CacheRead  *int `yaml:"cacheRead,omitempty"`
	CacheWrite *int `yaml:"cacheWrite,omitempty"`
}

// SessionRef points at an archived agent session transcript.
type SessionRef struct {
	// Archive is archive://<tenant>/<intent id>/sessions/<id>/.
	Archive string `yaml:"archive"`
	// Digest is the [Digest] of the archived manifest.
	Digest string `yaml:"digest"`
}

// PinnedFile is a file at a commit, with its digest.
type PinnedFile struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Commit is a full commit id.
	Commit string `yaml:"commit"`
	// Path is the file at that commit.
	Path string `yaml:"path"`
	// Digest is the [Digest] of its bytes.
	Digest string `yaml:"digest"`
}

// PinnedPath is a file in the intents repository, by repository-relative
// path, with its digest.
type PinnedPath struct {
	// Path is the file.
	Path string `yaml:"path"`
	// Digest is the [Digest] of its bytes.
	Digest string `yaml:"digest"`
}

// SliceRun is what became of one plan slice in an engineering run.
type SliceRun struct {
	// ID is the plan's slice id.
	ID string `yaml:"id"`
	// Status is done, split, merged or skipped.
	Status string `yaml:"status"`
	// PullRequests are the slice's pull requests.
	PullRequests []PullRequest `yaml:"pullRequests,omitempty"`
	// Deviation says how and why, unless done.
	Deviation string `yaml:"deviation,omitempty"`
}

// PullRequest is one pull request and its head commit.
type PullRequest struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Number is the pull request's number.
	Number int `yaml:"number"`
	// Head is its head commit.
	Head string `yaml:"head"`
}

// Verdicts are a technical run's two reviews.
type Verdicts struct {
	// Review is the blind code review.
	Review Verdict `yaml:"review"`
	// Security is the security review.
	Security Verdict `yaml:"security"`
}

// Verdict is one review's conclusion.
type Verdict struct {
	// Verdict is pass or concern.
	Verdict string `yaml:"verdict"`
	// Summary is one line.
	Summary string `yaml:"summary"`
	// Findings may be empty, but are always written.
	Findings []ReviewFinding `yaml:"findings"`
}

// ReviewFinding is one review finding.
type ReviewFinding struct {
	// Severity is info, low, medium, high or critical.
	Severity string `yaml:"severity"`
	// Text describes it.
	Text string `yaml:"text"`
	// At is owner/repo@commit:path[:line].
	At string `yaml:"at,omitempty"`
}

// OutcomeGrade grades one criterion of intent.md's rubric.
type OutcomeGrade struct {
	// ID is the rubric's outcome id.
	ID string `yaml:"id"`
	// Status is passing, failing or pending.
	Status string `yaml:"status"`
	// Evidence says what graded it.
	Evidence string `yaml:"evidence,omitempty"`
}

// ADRCheck is how a change sits with one ADR.
type ADRCheck struct {
	// ADR is owner/repo:path.
	ADR string `yaml:"adr"`
	// Result is pass, concern or n/a.
	Result string `yaml:"result"`
	// Note is an optional remark.
	Note string `yaml:"note,omitempty"`
}

// ADRProposal is a net-new ADR a change implies.
type ADRProposal struct {
	// Title, Scope, Context and Decision outline the ADR.
	Title    string `yaml:"title"`
	Scope    string `yaml:"scope"`
	Context  string `yaml:"context"`
	Decision string `yaml:"decision"`
	// Status is proposed, agreed or rejected.
	Status string `yaml:"status"`
	// Interruption is the hil/ number that decided it.
	Interruption *int `yaml:"interruption,omitempty"`
}

// Exposure is an operate run's flag ramp against a control group.
type Exposure struct {
	// Steps are the ramp's percentages.
	Steps []float64 `yaml:"steps"`
	// FinalPercent is where the ramp ended.
	FinalPercent float64 `yaml:"finalPercent"`
	// BurnInHours is the burn-in time.
	BurnInHours float64 `yaml:"burnInHours"`
	// Status is complete, paused or rolled-back.
	Status string `yaml:"status"`
}

// Metric compares the exposed cohort with control on one measure.
type Metric struct {
	// Name and Unit describe the measure.
	Name string `yaml:"name"`
	Unit string `yaml:"unit"`
	// Canary and Control are the two cohorts' values.
	Canary  float64 `yaml:"canary"`
	Control float64 `yaml:"control"`
	// Better is up or down.
	Better string `yaml:"better"`
	// Threshold is the acceptance threshold.
	Threshold string `yaml:"threshold"`
	// OK reports whether the threshold held.
	OK bool `yaml:"ok"`
}

// FlagRemoval names the fast-path intent that removes a flag.
type FlagRemoval struct {
	// Intent is that intent's id.
	Intent string `yaml:"intent"`
}

// RecordKind returns [KindRun].
func (*Run) RecordKind() string { return KindRun }

// BodyBytes returns the Markdown body.
func (r *Run) BodyBytes() []byte { return r.Body }

// runBody is the run body: an H1 "<Phase> run", then Summary and an
// optional Notes.
func runBody(phase string) bodySpec {
	title := RunTitle(phase)
	return bodySpec{
		h1:       equalH1("phase's run title", title),
		h1Want:   "# " + title,
		sections: []section{{name: "Summary", required: true}, {name: "Notes"}},
	}
}

// sessionURI is archive://<tenant>/<intent id>/sessions/<id>/.
var sessionURI = regexp.MustCompile(`^archive://[^/]+/([0-9]+)/sessions/[^/]+/$`)

// checkRunRules reports what the run schema leaves to lint and needs only
// the run file: session archives under this intent.
func checkRunRules(c *collector, r *Run) {
	for n, s := range r.Sessions {
		m := sessionURI.FindStringSubmatch(s.Archive)
		if m != nil && m[1] != r.Intent {
			c.errorf(r.src.line("sessions", fmt.Sprint(n), "archive"),
				"sessions[%d].archive: %s is not under this intent (archive://<tenant>/%s/sessions/<id>/)",
				n, s.Archive, r.Intent)
		}
	}
}
