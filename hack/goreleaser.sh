#!/bin/sh
# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT
#
# Run goreleaser versioned from the root package's vX.Y.Z tags only (the
# release and snapshot tasks in tasks.toml call this with their arguments).
#
# ktiro is a monorepo of release-please packages: the templates release as
# template-<name>--vX.Y.Z, on the same commit as the root vX.Y.Z when both
# release together, and on a commit of their own otherwise. GoReleaser has no
# OSS way to skip them by prefix (git.ignore_tags matches whole tag names
# exactly; ignore_tag_prefixes is Pro-only), so without this a snapshot taken
# after a template-only release would version itself from that template's
# tag. Pinning the current and previous tags to the nearest v[0-9]* tags makes
# both the release (its tag is at HEAD) and every snapshot resolve the root
# package's version. Either variable already set in the environment wins.
set -eu

current="${GORELEASER_CURRENT_TAG:-$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || true)}"
if [ -n "$current" ]; then
  GORELEASER_CURRENT_TAG="$current"
  export GORELEASER_CURRENT_TAG
  previous="${GORELEASER_PREVIOUS_TAG:-$(git describe --tags --abbrev=0 --match 'v[0-9]*' "$current^" 2>/dev/null || true)}"
  if [ -n "$previous" ]; then
    GORELEASER_PREVIOUS_TAG="$previous"
    export GORELEASER_PREVIOUS_TAG
  fi
fi

exec goreleaser "$@"
