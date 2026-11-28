// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package version

import "testing"

func TestDefaults(t *testing.T) {
	// The defaults are what an un-stamped `go build` reports; hack/build.sh
	// overrides all three through -ldflags -X.
	for name, tt := range map[string]struct{ got, want string }{
		"Version":   {Version, "dev"},
		"Commit":    {Commit, "none"},
		"BuildDate": {BuildDate, "unknown"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s = %q, want %q", name, tt.got, tt.want)
		}
	}
}

func TestString(t *testing.T) {
	restore := func(v, c, d string) func() {
		return func() { Version, Commit, BuildDate = v, c, d }
	}(Version, Commit, BuildDate)
	t.Cleanup(restore)

	Version, Commit, BuildDate = "v1.2.3", "abc1234", "2026-11-28T00:00:00Z"
	const want = "v1.2.3 (commit abc1234, built 2026-11-28T00:00:00Z)"
	if got := String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
