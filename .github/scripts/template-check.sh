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
# bun, markdownlint-cli2 and addlicense come from the toolchain at .mise/).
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
#   - for a template that is only a baseline (no files/): rendered for
#     bitwise-media-group, exactly the baseline, because that tenant adopts
#     the real repository instead of rendering it.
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
      if [ "$base" = bitwise-media-group ] && [ "$variant" = "$base" ] &&
        [ -d "$src/baseline" ] && [ ! -d "$src/files" ]; then
        diff -r -x .ktiro "$src/baseline" "$out" >/dev/null ||
          fail "$dir: rendered for bitwise-media-group, it is not exactly its baseline"
      fi
      lint "$out"
    done
  done
  echo "::endgroup::"
done
exit "$failed"
