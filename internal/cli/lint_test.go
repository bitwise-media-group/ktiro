// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import "testing"

func TestLintStub(t *testing.T) {
	for _, args := range [][]string{{"lint"}, {"lint", "."}} {
		_, err := execute(t, args...)
		assertNotImplemented(t, err, "ktiro lint", "M1")
	}
}
