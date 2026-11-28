// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package cli builds the ktiro command tree.
//
// root.go owns the root command, the shared Options and the exit-code
// plumbing. Every subcommand lives in its own file behind a
// newXxxCmd(*Options) *cobra.Command constructor, so a command can be
// replaced by rewriting its file alone: lint.go (ktiro lint), new.go (ktiro
// new intent), template.go (the ktiro template group) and version.go (ktiro
// version). Commands that have not landed yet return ErrNotImplemented,
// naming the roadmap milestone that delivers them.
package cli
