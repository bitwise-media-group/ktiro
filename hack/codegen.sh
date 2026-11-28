#!/usr/bin/env sh
# Copyright 2026 Bitwise Media Group Ltd.
# SPDX-License-Identifier: MIT
#
# Regenerate everything derived from api/v1alpha1: deepcopy methods and the
# CRD manifests in manifests/crds/. CI runs this and fails on drift
# (git diff --exit-code).
set -eu

controller-gen object:headerFile=hack/boilerplate.go.txt paths=./api/...
controller-gen crd paths=./api/... output:crd:dir=manifests/crds

# controller-gen writes no license header; the repo's addlicense gate wants
# one on every yaml file.
header="# Copyright 2026 Bitwise Media Group Ltd.
# SPDX-License-Identifier: MIT"
for crd in manifests/crds/*.yaml; do
    if ! head -1 "$crd" | grep -q '^# Copyright'; then
        printf '%s\n%s\n' "$header" "$(cat "$crd")" >"$crd.tmp"
        mv "$crd.tmp" "$crd"
    fi
done
