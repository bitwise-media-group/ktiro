// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package records

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDocsExamplesParse keeps docs/records honest: the first ```markdown example in each record's doc (```yaml for
// the pure YAML records) must pass Check on its own, so an example can never drift from the schema it documents.
func TestDocsExamplesParse(t *testing.T) {
	docs := map[string]string{
		"intent.md":       "intents/0128-invoice-zip-export/intent.md",
		"plan.md":         "intents/0128-invoice-zip-export/plan.md",
		"interruption.md": "intents/0128-invoice-zip-export/hil/003-interruption.md",
		"gate.md":         "intents/0128-invoice-zip-export/hil/004-gate.md",
		"run.md":          "intents/0128-invoice-zip-export/runs/technical.md",
		"policy.md":       "policy.md",
		"deployment.md":   "intents/0128-invoice-zip-export/deployments/001-production.yaml",
		"evidence.md":     "intents/0128-invoice-zip-export/evidence.yaml",
	}
	for doc, path := range docs {
		t.Run(doc, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "docs", "records", doc))
			if err != nil {
				t.Fatal(err)
			}
			example, ok := firstMarkdownBlock(string(data))
			if !ok {
				example, ok = firstFencedBlock(string(data), "yaml")
			}
			if !ok {
				t.Fatalf("%s has no ```markdown or ```yaml example", doc)
			}
			if _, ds := Check(path, []byte(example)); ds.HasErrors() {
				t.Errorf("the example in docs/records/%s does not pass Check:\n%v", doc, ds.Errors())
			}
		})
	}
}

// firstMarkdownBlock returns the body of the first fenced ```markdown block.
func firstMarkdownBlock(doc string) (string, bool) { return firstFencedBlock(doc, "markdown") }

// firstFencedBlock returns the body of the first fenced block of lang.
func firstFencedBlock(doc, lang string) (string, bool) {
	_, rest, ok := strings.Cut(doc, "```"+lang+"\n")
	if !ok {
		return "", false
	}
	block, _, ok := strings.Cut(rest, "\n```\n")
	return block + "\n", ok
}
