// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bitwise-media-group/ktiro/internal/records"
)

// newNewCmd builds the `ktiro new` group, which scaffolds new records.
func newNewCmd(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Scaffold a new ktiro record",
	}
	cmd.AddCommand(newNewIntentCmd(opts))
	return cmd
}

// newNewIntentCmd builds `ktiro new intent`: allocate the next id and write
// intents/<id>-<slug>/intent.md from the published intent schema.
func newNewIntentCmd(opts *Options) *cobra.Command {
	var n records.NewIntent
	var dir string
	cmd := &cobra.Command{
		Use:   "intent --title <title> --product <product> --author <sub_…> [--repo owner/name]... [--slug s]",
		Short: "Scaffold a new intent",
		Long: "Write intents/<id>-<slug>/intent.md under --dir (default .), taking the highest id in\n" +
			"intents/ plus one (ids are never reused, so gaps stay gaps) and deriving the slug from\n" +
			"the title unless --slug is given. The file holds the required frontmatter, any\n" +
			"--repo, and a body of the title and an empty ## Request to fill in. Prints its path.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(_ *cobra.Command, _ []string) error {
			n.Title = strings.TrimSpace(n.Title)
			if n.Title == "" || n.Product == "" || n.Author == "" {
				return errUsage(errors.New("--title, --product and --author are required"))
			}
			id, err := records.NextID(os.DirFS(dir))
			if err != nil {
				return err
			}
			n.ID = id
			in, data, err := records.Scaffold(n)
			if err != nil {
				if _, ok := errors.AsType[records.Diagnostics](err); ok {
					return errUsage(fmt.Errorf("the flags do not make a valid intent:\n%w", err))
				}
				return errUsage(err)
			}
			intentDir := filepath.Join(dir, records.IntentsDir, in.ID+"-"+in.Slug)
			if err := os.MkdirAll(filepath.Dir(intentDir), 0o755); err != nil {
				return err
			}
			if err := os.Mkdir(intentDir, 0o755); err != nil {
				return err
			}
			p := filepath.Join(intentDir, records.IntentFile)
			f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			if _, err := f.Write(data); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(opts.Out, p)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&n.Title, "title", "", "the intent's imperative, one-line title")
	f.StringVar(&n.Product, "product", "", "one of the Tenant's products")
	f.StringVar(&n.Author, "author", "", "the requester's subject id (sub_<ULID>), never a name or email")
	f.StringArrayVar(&n.Repositories, "repo", nil, "a repository the intent touches, owner/name (repeatable)")
	f.StringVar(&n.Slug, "slug", "", "the kebab-case slug (default: derived from the title)")
	f.StringVar(&dir, "dir", ".", "the intents repository to write into")
	return cmd
}
