// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"strings"
	"testing"
)

func TestTemplateVerify(t *testing.T) {
	ref, flags, digests := ociRegistry(t)
	for _, arg := range []string{ref.Repo() + ":" + edgeTwo, ref.Source() + "@" + digests[edgeTwo]} {
		t.Run(arg, func(t *testing.T) {
			out, err := execute(t, append([]string{"template", "verify", arg}, flags...)...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(out, "@"+digests[edgeTwo]+"\n") {
				t.Errorf("stdout = %q, want the reference at %s", out, digests[edgeTwo])
			}
		})
	}
	// A failed verification is a runtime failure: exit 1.
	var stdout, stderr strings.Builder
	args := append([]string{"template", "verify", ref.Repo() + ":unsigned"}, flags...)
	if code := run(t.Context(), args, &stdout, &stderr); code != ExitError {
		t.Errorf("exit code = %d, want %d (stderr %q)", code, ExitError, stderr.String())
	}
}

func TestTemplateVerifyFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"key and identity", []string{"--key", "k.pub", "--identity", "x"}, "none of the others can be"},
		{"identity and its regexp", []string{"--identity", "x", "--identity-regexp", "y"}, "none of the others"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := execute(t, append([]string{"template", "verify", "r.example/t/x:v1"}, tt.args...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}
