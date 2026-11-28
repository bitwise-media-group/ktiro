// Copyright 2026 BitWise Media Group Ltd
// SPDX-License-Identifier: MIT

//go:build withui

package ui

import (
	"embed"
	"io/fs"
)

// dist is the built single-file page (ui/dist), embedded only when compiled
// with -tags withui. `mise run build` builds the bundle first, then compiles
// with the tag. A bare `go build` uses the stub in embed_stub.go instead, so
// the package always compiles without the bundle.
//
//go:embed all:dist
var dist embed.FS

// Assets returns the embedded UI filesystem, rooted at the dist directory.
func Assets() (fs.FS, bool) {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, false
	}
	return sub, true
}
