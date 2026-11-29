// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"fmt"
	"strings"
)

// The gates, one per phase boundary.
const (
	GateIntentAccepted   = "intent-accepted"
	GatePlanApproved     = "plan-approved"
	GateReadyForReview   = "ready-for-review"
	GateTechnicallySound = "technically-sound"
	GateResultsAccepted  = "results-accepted"
	GateOutcomeConfirmed = "outcome-confirmed"
)

// Gate decision results.
const (
	ResultApproved         = "approved"
	ResultChangesRequested = "changes-requested"
	ResultAutoSkipped      = "auto-skipped"
)

// gateTitles are the gates' display names, which a gate's H1 repeats.
var gateTitles = map[string]string{
	GateIntentAccepted:   "Intent accepted",
	GatePlanApproved:     "Plan approved",
	GateReadyForReview:   "Ready for review",
	GateTechnicallySound: "Technically sound",
	GateResultsAccepted:  "Results accepted",
	GateOutcomeConfirmed: "Outcome confirmed",
}

// GateTitle returns a gate's display name, e.g. "Plan approved", or "" for
// an unknown gate.
func GateTitle(gate string) string { return gateTitles[gate] }

// gateSubjectFiles is the file, relative to the intent directory, each
// file-pinning gate decides on. ready-for-review pins pull request heads
// instead.
var gateSubjectFiles = map[string]string{
	GateIntentAccepted:   IntentFile,
	GatePlanApproved:     PlanFile,
	GateTechnicallySound: RunsDir + "/technical.md",
	GateResultsAccepted:  EvidenceDir + "/manifest.yaml",
	GateOutcomeConfirmed: RunsDir + "/operate.md",
}

// Gate is intents/<id>-<slug>/hil/NNN-gate.md: a planned stop at a phase
// boundary, and the one decision made there on one exact set of bytes. Its
// fields mirror schemas/records/gate.schema.json, in the schema's order,
// which is also the order [Render] writes them in. An open gate has no
// Decision.
type Gate struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindGate].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent; it matches the directory.
	Intent string `yaml:"intent"`
	// Number matches the filename's NNN prefix, in the sequence gates share
	// with interruptions.
	Number int `yaml:"number"`
	// Gate is the phase boundary, e.g. [GatePlanApproved].
	Gate string `yaml:"gate"`
	// Subject is what is being decided, pinned to exact bytes.
	Subject []GateSubject `yaml:"subject"`
	// Summary is one line for the approver's card.
	Summary string `yaml:"summary"`
	// Decision is added when the gate is decided.
	Decision *Decision `yaml:"decision,omitempty"`
	// Conversation points at the sealed conversation when the tenant
	// retains conversations (ADR 0008); only on a decided gate.
	Conversation *Conversation `yaml:"conversation,omitempty"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// GateSubject is one exact set of bytes a gate decides on: a file at a
// commit, or a pull request head.
type GateSubject struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Commit is a full commit id.
	Commit string `yaml:"commit"`
	// Path is a file at that commit; empty when the commit is the subject.
	Path string `yaml:"path,omitempty"`
	// Digest is the [Digest] of the file's bytes; set with Path.
	Digest string `yaml:"digest,omitempty"`
	// PullRequest is, for ready-for-review, the pull request whose head is
	// Commit.
	PullRequest *int `yaml:"pullRequest,omitempty"`
}

// Decision is a gate's one decision.
type Decision struct {
	// Result is approved, changes-requested or auto-skipped.
	Result string `yaml:"result"`
	// By is the deciding person's subject id; not set when auto-skipped.
	By string `yaml:"by,omitempty"`
	// Policy is the <gate>/<rule> in policy.md that allowed an auto-skip.
	Policy string `yaml:"policy,omitempty"`
	// Evidence copies the values the policy rule read: numbers, strings and
	// booleans by name. Render writes them in key order.
	Evidence map[string]any `yaml:"evidence,omitempty"`
	// Note is an optional remark.
	Note string `yaml:"note,omitempty"`
}

// RecordKind returns [KindGate].
func (*Gate) RecordKind() string { return KindGate }

// BodyBytes returns the Markdown body.
func (g *Gate) BodyBytes() []byte { return g.Body }

// Passed reports whether the gate was decided approved or auto-skipped.
func (g *Gate) Passed() bool {
	return g.Decision != nil && (g.Decision.Result == ResultApproved || g.Decision.Result == ResultAutoSkipped)
}

// gateBody is the gate body: an H1 named for the gate, then Summary.
func gateBody(gate string) bodySpec {
	title := GateTitle(gate)
	return bodySpec{
		h1:       equalH1("gate's name", title),
		h1Want:   "# " + title,
		sections: []section{{name: "Summary", required: true}},
	}
}

// checkGateRules reports what the gate schema leaves to lint and needs only
// the gate file: a conversation only once decided and at this gate's
// archive path, the policy rule belongs to this gate, and each subject
// entry has the shape its gate pins (a file with a digest, or a pull request
// head without a path). Which file is checked against the intent directory
// in [Lint].
func checkGateRules(c *collector, g *Gate) {
	missing := ""
	if g.Decision == nil {
		missing = "decision"
	}
	checkConversation(c, g.src, g.Conversation, missing, g.Intent, g.Number)
	if d := g.Decision; d != nil && d.Policy != "" {
		if prefix, _, _ := strings.Cut(d.Policy, "/"); prefix != g.Gate {
			c.errorf(g.src.line("decision", "policy"), "decision.policy: %s is a rule of gate %s, not %s",
				d.Policy, prefix, g.Gate)
		}
	}
	for n, s := range g.Subject {
		at := func(f string) int { return g.src.line("subject", fmt.Sprint(n), f) }
		switch g.Gate {
		case GateReadyForReview:
			if s.Path != "" {
				c.errorf(at("path"), "subject[%d].path: ready-for-review pins pull request heads, not files", n)
			}
			if s.PullRequest == nil {
				c.errorf(g.src.line("subject", fmt.Sprint(n)),
					"subject[%d].pullRequest: required: ready-for-review pins pull request heads", n)
			}
		default:
			if s.PullRequest != nil {
				c.errorf(at("pullRequest"), "subject[%d].pullRequest: only ready-for-review pins pull requests", n)
			}
			if s.Path == "" {
				c.errorf(g.src.line("subject", fmt.Sprint(n)), "subject[%d].path: required: %s pins %s", n, g.Gate,
					gateSubjectFiles[g.Gate])
			}
		}
	}
}
