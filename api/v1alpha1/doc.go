// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package v1alpha1 defines the ktiro.bitwisemedia.uk/v1alpha1 API.
//
// CRDs are kept to what GitOps declares. Records (intents, plans, human
// answers, run reports) live in git and runtime state lives in PostgreSQL, so
// the only kind here is Tenant: one organisation using ktiro, with its forge
// installation, its KMS key-encryption key, the git repositories its records
// and agents live in, the template channel it follows, and the agentgateway
// audience its tokens carry. The database is not on the Tenant: it belongs to
// the install and is shared by every tenant.
package v1alpha1
