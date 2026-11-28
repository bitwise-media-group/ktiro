// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import "testing"

func TestNewIntentStub(t *testing.T) {
	_, err := execute(t, "new", "intent")
	assertNotImplemented(t, err, "ktiro new intent", "M1")
}
