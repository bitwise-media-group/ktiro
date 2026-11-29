#!/usr/bin/env bash
# Copyright 2026 Bitwise Media Group Ltd.
# SPDX-License-Identifier: MIT
#
# Render every template the way a tenant receives it, and lint the result
# with the toolchain, so a change (a Renovate bump of baseline.ref above all)
# cannot release a template whose renders fail their own CI.
#
#   template-check.sh <ktiro> [<template-dir>...]   (default: templates/*/)
#
# Run from the repository root under `mise exec` (actionlint, shellcheck,
# bun, markdownlint-cli2, addlicense and yq come from the toolchain at .mise/).
# For each template it builds the tree its artifact carries, vendoring the
# baseline (`ktiro template build`, as `ktiro template publish` does), and
# renders every examples/*.yaml twice: as
# written, and with the bitwise-media-group org swapped for a longer one, so
# a rewrite that changes a line's length inside wrapped prose shows up as a
# lint-prose failure. Each render must then pass:
#
#   - actionlint over .github/workflows (with the render's own
#     .github/actionlint.yaml when it has one);
#   - the toolchain's prose and license checks (prose.sh check,
#     license.sh --check), run in the render with this repository's .mise/
#     standing in for the submodule the bootstrap adds;
#   - no path that the template's baseline.exclude matches, unless files/
#     produces it: excluded baseline files never reach a tenant;
#   - for a template that is only a baseline (no files/): rendered for
#     bitwise-media-group, exactly the vendored baseline, because that tenant
#     adopts the real repository instead of rendering it. The vendored
#     baseline is upstream less baseline.exclude (and its symlinks and
#     gitlinks), so the excluded paths are left out of the comparison too.
set -euo pipefail

ktiro="$(cd "$(dirname "${1:?usage: template-check.sh <ktiro> [<template-dir>...]}")" && pwd)/$(basename "$1")"
shift
repo="$(pwd)"
common="$repo/.mise/common/scripts"
[ -x "$common/prose.sh" ] || {
  echo "template-check: no toolchain at .mise/ (git submodule update --init)" >&2
  exit 1
}
if [ "$#" -eq 0 ]; then
  for d in templates/*/; do [ -f "$d/template.yaml" ] && set -- "$@" "${d%/}"; done
fi

# A tenant org as long as GitHub allows less one, so every length-changing
# rewrite moves text by 19 columns.
long_org="a-much-longer-tenant-organisation-name"

work="$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/template-check.XXXXXX")"
trap 'rm -rf "$work"' EXIT

failed=0
fail() {
  echo "::error::template-check: $*"
  failed=1
}

# glob_ere <glob>: a doublestar glob as an anchored ERE, as the engine
# matches baseline.exclude: ** spans directories, * and ? stay within one.
glob_ere() {
  local g="$1" re="" c
  while [ -n "$g" ]; do
    case "$g" in
      '**/'*) re+='(.*/)?' g="${g#'**/'}" ;;
      '/**') re+='(/.*)?' g="" ;;
      '**'*) re+='.*' g="${g#'**'}" ;;
      *)
        c="${g:0:1}" g="${g:1}"
        case "$c" in
          '*') re+='[^/]*' ;;
          '?') re+='[^/]' ;;
          '.' | '+' | '^' | '$' | '(' | ')' | '{' | '}' | '|' | "\\") re+="\\$c" ;;
          *) re+="$c" ;;
        esac
        ;;
    esac
  done
  printf '^%s$\n' "$re"
}

# check_excluded <src> <render-dir>: no rendered path matches
# baseline.exclude, unless files/ produces it (exclude is the baseline's).
check_excluded() {
  local src="$1" out="$2" globs rel
  globs="$(yq -r '.baseline.exclude // [] | .[]' "$src/template.yaml")"
  [ -n "$globs" ] || return 0
  local res=()
  while IFS= read -r g; do res+=(-e "$(glob_ere "$g")"); done <<<"$globs"
  while IFS= read -r rel; do
    [ -e "$src/files/$rel" ] || [ -e "$src/files/$rel.tmpl" ] ||
      fail "$out: $rel is excluded from the baseline but was rendered"
  done < <(cd "$out" && find . -type f ! -path ./.ktiro/template.lock | sed 's|^\./||' | grep -E "${res[@]}" || true)
}

# lint <render-dir>: the checks a rendered repository's own CI runs.
lint() {
  local out="$1" cfg=()
  # what the bootstrap adds: the .mise/ submodule, or for the toolchain
  # itself the self-hosting symlinks into its own tree (the engine drops
  # both). This repository's toolchain stands in for either.
  [ -e "$out/.mise/common" ] || { rm -rf "$out/.mise" && ln -s "$repo/.mise" "$out/.mise"; }
  if [ -d "$out/.github/workflows" ]; then
    [ -f "$out/.github/actionlint.yaml" ] && cfg=(-config-file "$out/.github/actionlint.yaml")
    (cd "$out" && actionlint ${cfg[@]+"${cfg[@]}"} .github/workflows/*.y*ml) || fail "$out: actionlint"
  fi
  (cd "$out" && "$common/prose.sh" check) || fail "$out: lint-prose"
  (cd "$out" && "$common/license.sh" --check) || fail "$out: license-check"
}

for dir in "$@"; do
  name="$(basename "$dir")"
  echo "::group::template $name"
  src="$work/$name/src"
  mkdir -p "$work/$name"
  # a baseline/ vendored by hand in the checkout is not what publishing builds
  cp -R "$dir" "$work/$name/copy"
  rm -rf "$work/$name/copy/baseline"
  "$ktiro" template build --from-dir "$work/$name/copy" --out "$src" || {
    fail "$dir: build"
    echo "::endgroup::"
    continue
  }
  examples=("$src"/examples/*.yaml)
  [ -e "${examples[0]}" ] || fail "$dir has no examples/*.yaml to render"
  for ex in "${examples[@]}"; do
    [ -e "$ex" ] || continue
    base="$(basename "$ex" .yaml)"
    sed "s/bitwise-media-group/$long_org/g" "$ex" >"$work/$name/$base.long.yaml"
    for variant in "$base" "$base.long"; do
      inputs="$ex"
      [ "$variant" = "$base" ] || inputs="$work/$name/$variant.yaml"
      out="$work/$name/out/$variant"
      if ! "$ktiro" template render --from-dir "$src" --inputs "$inputs" --out "$out"; then
        fail "$dir: render $variant"
        continue
      fi
      check_excluded "$src" "$out"
      if [ "$base" = bitwise-media-group ] && [ "$variant" = "$base" ] &&
        [ -d "$src/baseline" ] && [ ! -d "$src/files" ]; then
        diff -r -x .ktiro "$src/baseline" "$out" >/dev/null ||
          fail "$dir: rendered for bitwise-media-group, it is not exactly its vendored baseline"
      fi
      lint "$out"
    done
  done
  echo "::endgroup::"
done
exit "$failed"
