// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package v1alpha1

// Condition types. Every kind carries Ready; the rest are noted per kind.
const (
	// ConditionReady is the summary condition on every kind.
	ConditionReady = "Ready"
	// ConditionStalled marks an object that cannot progress without operator
	// action (for example, a namespace owned by something else).
	ConditionStalled = "Stalled"
	// ConditionNamespaceReady marks a Tenant whose namespace exists and is
	// labelled as the tenant's.
	ConditionNamespaceReady = "NamespaceReady"
)
