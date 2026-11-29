#!/usr/bin/env bash
# Copyright 2026 Bitwise Media Group Ltd.
# SPDX-License-Identifier: MIT
#
# Plan the release workflow's template publishing: which templates publish
# on this push, and how. Each template under templates/ is its own
# release-please package (component template-<name>, tagged
# template-<name>--v<version>), so each gets one entry, or none:
#
#   release  release-please tagged this commit template-<name>--vX.Y.Z: build
#            the release commit as X.Y.Z-edge.<ts>.g<commit>, then promote that
#            build to vX.Y.Z (ktiro template publish --mode edge, then
#            --mode promote)
#   edge     the push changed templates/<name>/ without releasing it: build
#            <next version>-edge.<ts>.g<commit>
#
# The reusable release workflow exposes release-please's outputs for the
# root package only (release_created, version), not its per-path ones
# (templates/<name>--release_created, paths_released), so a release is
# recognised by its tag on this commit, which release-please has created by
# the time this runs. The next version is the open release pull request's
# entry for the package when that is ahead of the last release, else the
# last release's next patch, as patchy-publish does for the root package.
# This planning stays here because the reusable release workflow cannot
# expose per-package outputs; `ktiro template publish` takes its result.
#
# Prints the plan and writes matrix=<JSON list of {name, mode, version}> and
# root_version=<the root package's next version> to $GITHUB_OUTPUT. A
# workflow_dispatch run, or a push whose changes cannot be listed, builds
# every template.
#
# Env: GH_TOKEN, GITHUB_REPOSITORY, GITHUB_SHA, GITHUB_EVENT_NAME,
# GITHUB_OUTPUT; BEFORE (github.event.before, empty outside a push);
# RELEASE_BRANCH (default release-please--branches--main). Needs gh and jq;
# reads .release-please-manifest.json from the checkout.
set -euo pipefail

: "${RELEASE_BRANCH:=release-please--branches--main}"
sha="${GITHUB_SHA:?}"
repo="${GITHUB_REPOSITORY:?}"
before="${BEFORE:-}"

# changed: the paths this push changed, one per line; "*" means every
# template is treated as changed. The compare API needs no history in the
# checkout (it lists up to 300 files, more than any one push here touches).
changed='*'
case "${GITHUB_EVENT_NAME:-}:$before" in
push:0000000000000000000000000000000000000000 | push: | workflow_dispatch:*) ;;
push:*)
  if files="$(gh api "repos/$repo/compare/$before...$sha" --jq '.files[].filename')"; then
    changed="$files"
    # the publisher (ktiro template publish: vendoring, packing) shapes every artifact
    if grep -q '^internal/oci/' <<<"$files"; then changed='*'; fi
  else
    echo "template-plan: cannot compare $before...$sha; treating every template as changed"
  fi
  ;;
esac

# The release pull request's manifest, when one is open.
pending="$(gh api "repos/$repo/contents/.release-please-manifest.json?ref=$RELEASE_BRANCH" \
  --jq '.content' 2>/dev/null | base64 -d 2>/dev/null || echo '{}')"

# newer <a> <b>: whether version a sorts after version b
newer() { [ "$1" != "$2" ] && [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -1)" = "$1" ]; }

# next_version <package path>: the version the package's next release will
# have. The release pull request's entry counts only when it is ahead of the
# last release: one pull request carries every package, so it can be open
# for one package while another's entry still reads its last release.
next_version() {
  local last next major minor patch
  last="$(jq -r --arg p "$1" '.[$p] // "0.0.0"' .release-please-manifest.json)"
  next="$(jq -r --arg p "$1" '.[$p] // ""' <<<"$pending" 2>/dev/null || true)"
  if [ -n "$next" ] && newer "$next" "$last"; then
    echo "$next"
    return
  fi
  IFS=. read -r major minor patch <<<"${last%%-*}"
  echo "$major.$minor.$((patch + 1))"
}

# The root package's next version, for the ktiro image and manifests' edge
# builds. patchy-publish's own lookup reads the release pull request's "."
# entry unconditionally, which a pull request open only for a template
# leaves at the last release, so the release workflow passes this instead.
root_version="$(next_version .)"
echo "template-plan: root (.): next $root_version"

entries=()
for manifest in templates/*/template.yaml; do
  dir="$(dirname "$manifest")"
  name="$(basename "$dir")"
  path="templates/$name"

  # a release of this package tagged on this commit (release-please's tags
  # are lightweight; an annotated one is peeled)
  released=""
  refs="$(gh api "repos/$repo/git/matching-refs/tags/template-$name--v" \
    --jq '.[] | [.ref, .object.type, .object.sha] | @tsv')"
  while IFS=$'\t' read -r ref type object; do
    [ -n "$ref" ] || continue
    if [ "$type" = tag ]; then
      object="$(gh api "repos/$repo/git/tags/$object" --jq '.object.sha')"
    fi
    if [ "$object" = "$sha" ]; then
      released="${ref#refs/tags/template-"$name"--v}"
    fi
  done <<<"$refs"
  if [ -n "$released" ]; then
    entries+=("$(jq -cn --arg n "$name" --arg v "$released" '{name: $n, mode: "release", version: $v}')")
    echo "template-plan: $name: release $released"
    continue
  fi

  if [ "$changed" != '*' ] && ! grep -q "^$dir/" <<<"$changed"; then
    echo "template-plan: $name: unchanged"
    continue
  fi
  next="$(next_version "$path")"
  entries+=("$(jq -cn --arg n "$name" --arg v "$next" '{name: $n, mode: "edge", version: $v}')")
  echo "template-plan: $name: edge $next"
done

matrix="$(printf '%s\n' "${entries[@]+"${entries[@]}"}" | jq -cs 'map(select(. != null))')"
{
  echo "matrix=$matrix"
  echo "root_version=$root_version"
} >>"${GITHUB_OUTPUT:-/dev/stdout}"
