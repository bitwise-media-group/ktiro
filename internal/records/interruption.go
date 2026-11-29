// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"regexp"
	"strconv"
)

// Interruption is intents/<id>-<slug>/hil/NNN-interruption.md: an agent
// stopping the flow because it needs a person. Its fields mirror
// schemas/records/interruption.schema.json, in the schema's order, which is
// also the order [Render] writes them in.
//
// The record holds only the question, its options and the final answer or
// withdrawal. The follow-up conversation is not kept in git (ADR 0008),
// only a pointer to its sealed archive once resolved: the agent may revise
// Options in place until the interruption is answered, so an answer's
// choices name labels of Options as they stand in the file.
//
// The booleans with schema defaults are pointers, so an explicit value
// survives a Parse and Render round trip; use [Interruption.MultiSelectOn]
// and [Interruption.OtherAllowed] for the effective values.
type Interruption struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindInterruption].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent; it matches the directory.
	Intent string `yaml:"intent"`
	// Number matches the filename's NNN prefix. Interruptions and gates
	// share one sequence per intent.
	Number int `yaml:"number"`
	// Phase is the lifecycle phase the agent was in.
	Phase string `yaml:"phase"`
	// AskedBy is the agent, and the plan slice when a sub-agent asks.
	AskedBy AskedBy `yaml:"askedBy"`
	// Trigger is why the agent stopped.
	Trigger string `yaml:"trigger"`
	// Confidence is the agent's confidence in its recommendation; required
	// when Trigger is low-confidence.
	Confidence *float64 `yaml:"confidence,omitempty"`
	// Header is a short label for the card; the body's H1 repeats it.
	Header string `yaml:"header"`
	// Question is one question, ending in a question mark.
	Question string `yaml:"question"`
	// MultiSelect allows more than one choice. Nil means the default, false.
	MultiSelect *bool `yaml:"multiSelect,omitempty"`
	// AllowOther accepts a free-text answer. Nil means the default, true.
	AllowOther *bool `yaml:"allowOther,omitempty"`
	// Options are the choices: two to four, revised in place until answered.
	Options []Option `yaml:"options"`
	// Answer is the resolution.
	Answer *Answer `yaml:"answer,omitempty"`
	// Withdrawn is set when the agent no longer needs an answer.
	Withdrawn *Withdrawn `yaml:"withdrawn,omitempty"`
	// Conversation points at the sealed conversation when the tenant
	// retains conversations (ADR 0008); only on a resolved interruption.
	Conversation *Conversation `yaml:"conversation,omitempty"`

	// Body is the Markdown after the frontmatter, byte for byte.
	Body []byte `yaml:"-"`

	src *source // where the record was parsed from; nil when built in code
}

// AskedBy says which agent raised an interruption.
type AskedBy struct {
	// Agent is one of the nine agent ids.
	Agent string `yaml:"agent"`
	// Slice is the plan slice, when an engineering sub-agent asks.
	Slice string `yaml:"slice,omitempty"`
}

// Option is one choice offered to a person.
type Option struct {
	// Label is unique among the options and is what answer.choices names.
	Label string `yaml:"label"`
	// Description explains the option.
	Description string `yaml:"description"`
	// Recommended marks the agent's recommendation; at most one option.
	Recommended *bool `yaml:"recommended,omitempty"`
	// Preview is what the option produces: a snippet, a mock-up.
	Preview string `yaml:"preview,omitempty"`
	// PreviewLang is the preview's language, for highlighting.
	PreviewLang string `yaml:"previewLang,omitempty"`
}

// Answer resolves an interruption.
type Answer struct {
	// Choices name labels of the options.
	Choices []string `yaml:"choices,omitempty"`
	// Other is free text, accepted when allowOther.
	Other string `yaml:"other,omitempty"`
	// Note is an optional remark.
	Note string `yaml:"note,omitempty"`
	// By is the subject id of the person who answered.
	By string `yaml:"by"`
}

// Conversation is a tamper-evident pointer to a resolved interruption's or
// gate's conversation, sealed in the tenant's compliance-hold archive
// (ADR 0008). The conversation itself is never in git.
type Conversation struct {
	// Archive is archive://<tenant>/<intent id>/hil/<NNN>/.
	Archive string `yaml:"archive"`
	// Digest is the [Digest] of the archived manifest.json.
	Digest string `yaml:"digest"`
}

// Withdrawn records that the agent no longer needs an answer.
type Withdrawn struct {
	// Reason says why.
	Reason string `yaml:"reason"`
}

// RecordKind returns [KindInterruption].
func (*Interruption) RecordKind() string { return KindInterruption }

// BodyBytes returns the Markdown body.
func (q *Interruption) BodyBytes() []byte { return q.Body }

// MultiSelectOn is MultiSelect with its schema default, false, applied.
func (q *Interruption) MultiSelectOn() bool { return q.MultiSelect != nil && *q.MultiSelect }

// OtherAllowed is AllowOther with its schema default, true, applied.
func (q *Interruption) OtherAllowed() bool { return q.AllowOther == nil || *q.AllowOther }

// archiveURI is archive://<tenant>/<intent id>/hil/<NNN>/.
var archiveURI = regexp.MustCompile(`^archive://[^/]+/([0-9]+)/hil/([0-9]+)/$`)

// checkConversation reports a conversation pointer on an unresolved record
// (missing names what would resolve it, "" when resolved),
// or one whose archive path names another intent or number. The tenant
// segment cannot be checked from the repository.
func checkConversation(c *collector, src *source, conv *Conversation, missing, intent string, number int) {
	if conv == nil {
		return
	}
	if missing != "" {
		c.errorf(src.line("conversation"), "conversation: only a resolved record points at its archived "+
			"conversation, and this one has no %s", missing)
	}
	m := archiveURI.FindStringSubmatch(conv.Archive)
	if m == nil {
		return // the schema reports the malformed URI
	}
	if n, _ := strconv.Atoi(m[2]); m[1] != intent || n != number {
		c.errorf(src.line("conversation", "archive"), "conversation.archive: %s is not this record's archive "+
			"(archive://<tenant>/%s/hil/%03d/)", conv.Archive, intent, number)
	}
}
