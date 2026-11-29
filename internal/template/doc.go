// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package template renders ktiro templates and keeps repositories rendered
// from them current (docs/adr/0007-templates-as-signed-oci-artifacts.md).
//
// A template is a tree with a template.yaml manifest at its root, its own
// files under files/, and an optional baseline/: a baseline repository
// vendored at build time. A [Source] supplies the tree as an [fs.FS]; a
// [DirSource] reads a directory, and the OCI client supplies published
// artifacts through [FSSource] or its own Source.
//
// Rendering, adapted from dotty's internal/scaffold:
//
//   - the baseline is copied, less the files its exclude globs match, with
//     the manifest's rewrites applied to its text files (each `to` rendered
//     against the inputs first; files containing a NUL byte are binary and
//     never rewritten);
//   - files/ is overlaid on top. Files matching the manifest's render
//     allowlist ([DefaultRender] unless the manifest states its own) go
//     through text/template with a small, pure FuncMap and missingkey=error,
//     and lose a .tmpl suffix; every other file is copied byte for byte, so
//     files with their own {{ … }} survive;
//   - file modes are normalised the way git tracks them, 0644 or 0755.
//
// Inputs are validated against the manifest's JSON Schema, whose root must
// be closed (additionalProperties: false), and exposed to templates as `.`,
// with the first letter of every key upper-cased: an input tenant.org is
// {{ .Tenant.Org }}. text/template's index function returns
// the zero value for a missing key, so an optional input reads as
// {{ index .Tenant "Region" | default "eu-west-1" }}.
//
// A manifest's requires names templates a tenant must have rendered, into
// other repositories, first. The engine validates and exposes it for
// onboarding to order by, and does not enforce it.
//
// Every render is recorded in the repository's .ktiro/template.lock, and
// [Update] uses the lock to three-way merge a newer template version into a
// repository without losing the repository's own changes.
package template
