// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"fmt"
	"strings"
)

// EvidenceFile is an intent directory's evidence.yaml.
const EvidenceFile = "evidence.yaml"

// Evidence is intents/<id>-<slug>/evidence.yaml: what a business reviewer
// saw, pinned to the deployment it was captured against. Its blobs live
// outside git (ADR 0009). It is a pure YAML record. Its fields mirror
// schemas/records/evidence.schema.json, in the schema's order, which is also
// the order [Render] writes them in.
type Evidence struct {
	// APIVersion is always [APIVersion].
	APIVersion string `yaml:"apiVersion"`
	// Kind is always [KindEvidence].
	Kind string `yaml:"kind"`
	// Intent is the id of the intent; it matches the directory.
	Intent string `yaml:"intent"`
	// Deployment pins the deployments/NNN-<environment>.yaml captured
	// against.
	Deployment PinnedPath `yaml:"deployment"`
	// Items are the pieces of evidence.
	Items []EvidenceItem `yaml:"items"`

	src *source // where the record was parsed from; nil when built in code
}

// EvidenceItem is one piece of evidence: a blob, or a docs preview.
type EvidenceItem struct {
	// ID is unique in the file: E1, E2, ...
	ID string `yaml:"id"`
	// Kind is screenshot, video, docs-preview, http-exchange or log.
	Kind string `yaml:"kind"`
	// Title and Caption describe it.
	Title   string `yaml:"title"`
	Caption string `yaml:"caption"`
	// Surface is portal, email, docs, api or cli.
	Surface string `yaml:"surface"`
	// Covers are the intent's outcome ids it demonstrates.
	Covers []string `yaml:"covers"`
	// Before marks a before shot, naming the after item.
	Before string `yaml:"before,omitempty"`
	// Blob is the stored blob, for every kind but docs-preview.
	Blob *EvidenceBlob `yaml:"blob,omitempty"`
	// Captured says who recorded it, and how.
	Captured *Captured `yaml:"captured,omitempty"`
	// Preview is a docs-preview's non-live docs deploy.
	Preview *DocsPreview `yaml:"preview,omitempty"`
}

// EvidenceBlob pins a blob in the tenant's evidence store.
type EvidenceBlob struct {
	// URI is evidence://<tenant>/sha256:<hex>.
	URI string `yaml:"uri"`
	// Digest repeats the URI's digest.
	Digest string `yaml:"digest"`
	// MediaType is the blob's media type.
	MediaType string `yaml:"mediaType"`
	// Bytes is its size.
	Bytes int64 `yaml:"bytes"`
}

// Captured says who recorded an item, and how.
type Captured struct {
	// By is the capturing agent.
	By CapturedBy `yaml:"by"`
	// Viewport is WIDTHxHEIGHT for visual items.
	Viewport string `yaml:"viewport,omitempty"`
	// Theme is light or dark.
	Theme string `yaml:"theme,omitempty"`
	// Method is browser, computer-use or visual-test.
	Method string `yaml:"method"`
	// Script is the committed capture code a visual-test item ran.
	Script *CaptureScript `yaml:"script,omitempty"`
}

// CapturedBy is the agent that captured an item: always the evidence
// agent, blind to the implementation.
type CapturedBy struct {
	// Agent is "evidence".
	Agent string `yaml:"agent"`
}

// CaptureScript is the committed capture code behind a visual-test item.
type CaptureScript struct {
	// Repo is owner/name.
	Repo string `yaml:"repo"`
	// Commit is a full commit id.
	Commit string `yaml:"commit"`
	// Path is the script's path at that commit.
	Path string `yaml:"path"`
}

// DocsPreview is a non-live docs deploy, diffed against another.
type DocsPreview struct {
	// Site is the docs site.
	Site string `yaml:"site"`
	// Deploy is <yyyymmddhhmmss>-<sha>.
	Deploy string `yaml:"deploy"`
	// Against is live or another deploy.
	Against string `yaml:"against"`
}

// RecordKind returns [KindEvidence].
func (*Evidence) RecordKind() string { return KindEvidence }

// BodyBytes returns nil: evidence is pure YAML.
func (*Evidence) BodyBytes() []byte { return nil }

func (*Evidence) pureYAML() {}

// checkEvidenceRules reports what the evidence schema leaves to lint and
// needs only the file: unique item ids, before naming another item, and
// each blob URI carrying the blob's digest.
func checkEvidenceRules(c *collector, e *Evidence) {
	ids := map[string]int{}
	for n, it := range e.Items {
		if first, ok := ids[it.ID]; ok {
			c.errorf(e.src.line("items", fmt.Sprint(n), "id"), "items[%d].id: %s is already the id of items[%d]",
				n, it.ID, first)
			continue
		}
		ids[it.ID] = n
	}
	for n, it := range e.Items {
		at := func(f ...string) int { return e.src.line(append([]string{"items", fmt.Sprint(n)}, f...)...) }
		switch _, ok := ids[it.Before]; {
		case it.Before == "":
		case it.Before == it.ID:
			c.errorf(at("before"), "items[%d].before: %s names the item itself", n, it.Before)
		case !ok:
			c.errorf(at("before"), "items[%d].before: there is no item %s", n, it.Before)
		}
		if b := it.Blob; b != nil {
			if _, digest, _ := strings.Cut(strings.TrimPrefix(b.URI, "evidence://"), "/"); digest != b.Digest {
				c.errorf(at("blob", "uri"), "items[%d].blob.uri: its digest %s is not blob.digest %s", n, digest, b.Digest)
			}
		}
	}
}
