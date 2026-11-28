// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"strings"
	"testing"
)

func TestTemplateStubs(t *testing.T) {
	tests := []struct {
		args      []string
		milestone string
	}{
		{[]string{"template", "render"}, "M1"},
		{[]string{"template", "diff"}, "M1"},
		{[]string{"template", "update"}, "M1"},
		{[]string{"template", "update", "--from-dir", "."}, "M1"},
		{[]string{"template", "update", "--channel", "stable"}, "M2"},
		{[]string{"template", "pull"}, "M2"},
		{[]string{"template", "verify"}, "M2"},
		{[]string{"template", "build"}, "M2"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			_, err := execute(t, tt.args...)
			assertNotImplemented(t, err, "ktiro template "+tt.args[1], tt.milestone)
		})
	}
}

func TestTemplateUpdateSourcesAreExclusive(t *testing.T) {
	_, err := execute(t, "template", "update", "--from-dir", ".", "--channel", "stable")
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Errorf("error = %v, want a mutually-exclusive flags error", err)
	}
}
