// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// execute runs the command tree with args, returning what it wrote to stdout
// and the error ExecuteContext returned. Exit codes and stderr are run's
// business; TestRun covers them.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut strings.Builder
	opts := &Options{Out: &out, ErrOut: &errOut}
	root := NewRoot(opts)
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

// assertNotImplemented checks that a stub returned ErrNotImplemented and
// that its message names the command and the milestone delivering it.
func assertNotImplemented(t *testing.T, err error, path, milestone string) {
	t.Helper()
	if !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("error = %v, want ErrNotImplemented", err)
	}
	want := path + ": not implemented yet (" + milestone + ")"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, err := execute(t, args...)
			if err != nil {
				t.Fatalf("Execute() error = %v", err)
			}
			const want = "ktiro dev (commit none, built unknown)\n"
			if out != want {
				t.Errorf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestCommandTree(t *testing.T) {
	root := NewRoot(&Options{})
	for _, path := range [][]string{
		{"version"},
		{"lint"},
		{"new", "intent"},
		{"template", "render"},
		{"template", "diff"},
		{"template", "update"},
		{"template", "pull"},
		{"template", "verify"},
		{"template", "build"},
	} {
		cmd, rest, err := root.Find(path)
		if err != nil || len(rest) != 0 || cmd.Name() != path[len(path)-1] {
			t.Errorf("Find(%v) = %q, %v, %v; want the %q command", path, cmd.CommandPath(), rest, err, path)
		}
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		want       int
		wantStderr string
	}{
		{"success", []string{"version"}, ExitOK, ""},
		{"help", nil, ExitOK, ""},
		{"unknown flag is a usage error", []string{"--bogus"}, ExitUsage, "Run 'ktiro --help' for usage."},
		{"extra argument is a usage error", []string{"version", "extra"}, ExitUsage, "unknown command"},
		{"too many paths is a usage error", []string{"lint", "a", "b"}, ExitUsage, "accepts at most 1 arg"},
		{"stub is a runtime failure", []string{"lint"}, ExitError, "error: ktiro lint: not implemented yet (M1)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut strings.Builder
			if got := run(context.Background(), tt.args, &out, &errOut); got != tt.want {
				t.Errorf("run(%v) = %d, want %d (stderr %q)", tt.args, got, tt.want, errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tt.wantStderr)
			}
		})
	}
}
