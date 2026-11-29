---
name: docs-site
description:
  Keep a repository's documentation true as its behaviour changes, covering the Zensical docs site (zensical.toml and
  docs/), its navigation, the README, generated references, house prose rules, and checking with mise run docs-build and
  lint. Use when an engineering or knowledge agent changes user-visible or operator-visible behaviour, adds a command,
  flag, API or configuration option, adds a docs page, or fixes a docs build.
---

# The docs site

Done includes docs. A change that a user or an operator would notice is documented in the same changeset, wherever they
would look for it.

## Where docs live

- **The docs site**: `zensical.toml` at the root, with pages under `docs/`. The navigation in `zensical.toml` lists
  every page, so a new page needs a nav entry.
- **The README**: what the repository is, how to run it, and where the docs are. Keep it short, and link to the site for
  depth.
- **Generated references**: some repositories generate a CLI or API reference with a repo-local `docs` task. Change the
  source (command help, doc comments, schema descriptions), regenerate, and commit the output. Never edit generated
  pages by hand.
- **ADRs** under `docs/adr/` record decisions. You do not change an accepted ADR in a slice (the `adr-lookup` skill).

## What to write

- Change the page that describes the behaviour, instead of adding a note somewhere else. Remove what is no longer true.
- Lead with what the reader can do. Show a real command or configuration that works, in a fenced block with a language.
- Name configuration, flags and fields exactly as the code spells them, with defaults and units.
- For a change behind a flag, say so and name the flag.
- No personal data, no secrets, no internal hostnames that are not meant to be public.

## Prose rules

The toolchain lints every Markdown file: bun fmt (Prettier-compatible, wrapping at 120 columns) and markdownlint, with
the repository's own config when it carries one. Run `mise run fmt`, then `mise run lint`. Fenced blocks always have a
language, headings go in order, and lines stay within 120 columns outside tables.

## Checking

Run `mise run docs-build`. It builds the site, skips with a message when there is no `zensical.toml`, and fails on a
broken page or a missing navigation entry. CI runs it on every pull request.
