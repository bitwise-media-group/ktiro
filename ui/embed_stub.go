// Copyright 2026 BitWise Media Group Ltd
// SPDX-License-Identifier: MIT

//go:build !withui

package ui

import "io/fs"

// Assets reports that no UI bundle is embedded. A bare `go build` compiles
// this stub so the module builds without the bundle; the real assets are
// embedded by embed_ui.go under -tags withui (see `mise run build`).
func Assets() (fs.FS, bool) { return nil, false }
