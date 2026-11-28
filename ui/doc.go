// Copyright 2026 BitWise Media Group Ltd
// SPDX-License-Identifier: MIT

// Package ui is the ktiro web UI: the Preact prototype under src/, bundled by
// build.ts into one self-contained dist/index.html. The Go side of the
// package only embeds that bundle, so cmd/ktiro-server (M6) can serve it from
// the binary. The bundle is embedded under -tags withui (embed_ui.go, built
// after `mise run ui`); a bare `go build` compiles the stub in embed_stub.go,
// so the module always builds without bun.
//
// Until the server lands the page still runs on its in-memory demo data
// (src/store.ts, src/data). Demo mode stays behind a build flag once the page
// switches to the API.
package ui
