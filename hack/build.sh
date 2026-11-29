#!/bin/sh
# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT
#
# Build every ktiro binary into bin/: one per directory under cmd/ (the ktiro
# CLI now; ktiro-controller in M5 and ktiro-server in M6). Same ldflags
# contract as the go archetype's build.sh: version metadata stamped into
# internal/version. MODULE/VERSION/COMMIT/DATE/LDFLAGS override the derived
# defaults. BUILD_TAGS defaults to withui, which embeds the UI bundle
# (ui/dist; `mise run build` runs the ui task first); BUILD_TAGS='' compiles
# the stub instead.
set -eu

module="${MODULE:-$(go list -m)}"
# the root package's vX.Y.Z tags only, never a template's template-<name>--vX.Y.Z
version="${VERSION:-$(git describe --tags --match 'v[0-9]*' --always --dirty 2>/dev/null || echo dev)}"
commit="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}"
date="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
ldflags="${LDFLAGS:--s -w \
  -X $module/internal/version.Version=$version \
  -X $module/internal/version.Commit=$commit \
  -X $module/internal/version.BuildDate=$date}"
tags="${BUILD_TAGS-withui}"
mkdir -p bin
for dir in cmd/*/; do
  app=$(basename "$dir")
  CGO_ENABLED=0 go build -trimpath -tags "$tags" -ldflags "$ldflags" -o "bin/$app" "./cmd/$app"
done
