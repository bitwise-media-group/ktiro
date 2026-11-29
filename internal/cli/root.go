// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/version"
)

// Exit codes. A CLI that only ever returns 1 forces scripts to grep stderr, so
// the cases a caller might reasonably branch on get their own code.
const (
	// ExitOK reports success.
	ExitOK = 0
	// ExitError reports a runtime failure.
	ExitError = 1
	// ExitUsage reports a malformed invocation. Cobra's own errors land here.
	ExitUsage = 2
)

// ErrNotImplemented is returned by commands whose roadmap milestone has not
// landed yet. Match it with errors.Is.
var ErrNotImplemented = errors.New("not implemented yet")

// Options carries the state shared by the whole command tree. One instance
// is built per process (or per test) and handed to every constructor.
type Options struct {
	// Out and ErrOut are the streams commands write to. They live here rather
	// than as globals so tests can capture them. Out is reserved for data a
	// caller might pipe; narration goes to ErrOut.
	Out    io.Writer
	ErrOut io.Writer
}

// notImplemented is the error a stub command returns: the command path, then
// ErrNotImplemented, then the milestone that delivers it, e.g. "ktiro lint:
// not implemented yet (M1)". It hangs off Options so a stub's constructor has
// the same signature as the real command that replaces it.
//
//nolint:unparam // only M2 stubs remain today; later milestones add their own.
func (*Options) notImplemented(cmd *cobra.Command, milestone string) error {
	return fmt.Errorf("%s: %w (%s)", cmd.CommandPath(), ErrNotImplemented, milestone)
}

// NewRoot builds the ktiro command tree against opts.
func NewRoot(opts *Options) *cobra.Command {
	root := &cobra.Command{
		Use:   "ktiro",
		Short: "Work with ktiro records and templates from the terminal",
		Long: "ktiro lints and scaffolds the records an intent-driven software factory keeps in\n" +
			"git (intents, plans, human-in-the-loop answers, run reports), and renders, updates\n" +
			"and verifies the templates that tenants' repositories are built from.",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("{{.Name}} {{.Version}}\n")

	root.AddCommand(
		newVersionCmd(opts),
		newLintCmd(opts),
		newNewCmd(opts),
		newTemplateCmd(opts),
	)
	return root
}

// Execute builds and runs the CLI against the process arguments and streams,
// returning the process exit code. main is the only place allowed to call
// os.Exit.
func Execute() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

// run is Execute with its inputs explicit, so tests can drive the whole CLI.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts := &Options{Out: stdout, ErrOut: stderr}
	root := NewRoot(opts)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	// A flag or argument mistake is a usage error, not a failure. Cobra
	// reports it through the same path as a runtime error, so tag it here.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return errUsage(err) })

	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	_, _ = fmt.Fprintln(stderr, "error:", err)
	if isUsage(err) {
		_, _ = fmt.Fprintln(stderr, "\nRun 'ktiro --help' for usage.")
		return ExitUsage
	}
	// A command with an outcome a caller may branch on (template update's
	// conflicts, ExitConflict) carries its own code.
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return ExitError
}

// usageError marks an error as the caller's mistake rather than a failure, so
// run can print the usage hint and return ExitUsage.
type usageError struct{ err error }

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// errUsage wraps err as a usage error.
func errUsage(err error) error { return &usageError{err: err} }

// isUsage reports whether err is a usage mistake.
func isUsage(err error) bool {
	var ue *usageError
	return errors.As(err, &ue)
}

// usageArgs wraps a cobra positional-argument validator so its failures are
// usage errors (exit 2) rather than runtime failures.
func usageArgs(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return errUsage(err)
		}
		return nil
	}
}
