// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package template

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDocsExamplesParse keeps docs/records/template.md and template-lock.md
// honest, as internal/records' test of the same name does for the records:
// template.md's first ```yaml block must be a valid manifest, and every whole
// lock in template-lock.md must parse. The example is not compared with the
// toolchain template it was copied from: release-please and Renovate change
// that manifest (its version, its baseline.ref) on every release and bump.
func TestDocsExamplesParse(t *testing.T) {
	t.Run("template.md", func(t *testing.T) {
		blocks := yamlBlocks(t, "template.md")
		if _, err := ParseManifest([]byte(blocks[0])); err != nil {
			t.Fatalf("the example in docs/records/template.md does not parse: %v", err)
		}
	})
	t.Run("template-lock.md", func(t *testing.T) {
		n := 0
		for _, block := range yamlBlocks(t, "template-lock.md") {
			if !strings.Contains(block, "kind: TemplateLock") {
				continue
			}
			n++
			if _, err := ParseLock([]byte(block)); err != nil {
				t.Errorf("lock %d in docs/records/template-lock.md does not parse: %v", n, err)
			}
		}
		if n == 0 {
			t.Errorf("docs/records/template-lock.md has no ```yaml lock")
		}
	})
}

// yamlBlocks returns the bodies of the fenced ```yaml blocks in a
// docs/records file, failing when there are none.
func yamlBlocks(t *testing.T, doc string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "records", doc))
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	rest := string(data)
	for {
		var ok bool
		if _, rest, ok = strings.Cut(rest, "```yaml\n"); !ok {
			break
		}
		var block string
		if block, rest, ok = strings.Cut(rest, "\n```\n"); !ok {
			break
		}
		blocks = append(blocks, block+"\n")
	}
	if len(blocks) == 0 {
		t.Fatalf("docs/records/%s has no ```yaml example", doc)
	}
	return blocks
}
