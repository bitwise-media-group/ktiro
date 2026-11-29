// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"path/filepath"
	"testing"

	"github.com/bitwise-media-group/ktiro/internal/template"
)

func TestTemplateRender(t *testing.T) {
	_, target := rendered(t)
	if got := readFile(t, filepath.Join(target, "README.md")); got != "# acme\n" {
		t.Errorf("README.md = %q, want it rendered", got)
	}
	lock, err := template.ReadLock(target)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := lock.Entry("app"); !ok || e.Version != "1.0.0" || e.Inputs["org"] != "acme" {
		t.Errorf("lock entry = %+v, %v; want app@1.0.0 with the inputs", e, ok)
	}
}
