// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/records"
)

// ErrLintFailed is returned, wrapped, by `ktiro lint` when it found errors.
// Match it with errors.Is; the command exits 1 (ExitError).
var ErrLintFailed = errors.New("lint found errors")

// newLintCmd builds `ktiro lint [path]`: validate the records of the intents
// repository at path (default: the current directory) against the published
// record schemas and the rules across files.
func newLintCmd(opts *Options) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "lint [path]",
		Short: "Validate the ktiro records under path (default: the current directory)",
		Long: "Validate every record in the intents repository at path (default .): each intent.md,\n" +
			"plan.md and hil/NNN-interruption.md against its published JSON Schema and body rules,\n" +
			"then the rules across files (directory names, unique ids, references between intents,\n" +
			"plan coverage and slice graph, hil/ numbering).\n\n" +
			"Findings print as `path:line: error|warning: message`, sorted, on stdout; --format json\n" +
			"prints them as one JSON document instead. Exits 1 when there are errors; warnings alone\n" +
			"(a stale plan, an unknown file, an empty section) exit 0.",
		Args: usageArgs(cobra.MaximumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			if format != "text" && format != "json" {
				return errUsage(fmt.Errorf("--format must be text or json, not %q", format))
			}
			root := targetArg(args)
			info, err := os.Stat(root)
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return fmt.Errorf("%s is not a directory: lint takes an intents repository", root)
			}
			ds, err := records.Lint(os.DirFS(root), records.LintOptions{})
			if err != nil {
				return err
			}
			for i := range ds {
				ds[i].Path = filepath.ToSlash(filepath.Join(root, filepath.FromSlash(ds[i].Path)))
			}
			if format == "json" {
				err = ds.WriteJSON(opts.Out)
			} else {
				err = ds.WriteText(opts.Out)
			}
			if err != nil {
				return err
			}
			errs, warns := len(ds.Errors()), len(ds.Warnings())
			if errs > 0 {
				return fmt.Errorf("%w: %s, %s", ErrLintFailed, plural(errs, "error"), plural(warns, "warning"))
			}
			if format == "text" {
				_, _ = fmt.Fprintf(opts.ErrOut, "lint: no errors, %s\n", plural(warns, "warning"))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "output format: text or json")
	return cmd
}

// plural formats a count of things.
func plural(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
