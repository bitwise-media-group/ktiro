// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package v1alpha1

// Label and finalizer keys shared by every ktiro component. Labels exist only
// for selectors; the truth behind a label value always lives in the owning
// object's spec.
const (
	// LabelTenant carries the tenant slug on everything ktiro creates for a
	// tenant, starting with its namespace.
	LabelTenant = "ktiro.bitwisemedia.uk/tenant"

	// FinalizerTenant holds a Tenant until its namespace and the resources
	// ktiro created for it are cleaned up.
	FinalizerTenant = "ktiro.bitwisemedia.uk/tenant"
)

// DNSLabelPattern validates an RFC 1123 DNS label: lower-case alphanumerics
// and '-', starting and ending with an alphanumeric.
const DNSLabelPattern = `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`

// GitRepository locates a git repository and the ref ktiro tracks in it.
type GitRepository struct {
	// URL of the repository, e.g. "https://github.com/acme/ktiro-intents".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https://[^@\s]+$`
	URL string `json:"url"`
	// Ref is the branch or tag to track; empty means the repository's
	// default branch.
	// +optional
	// +kubebuilder:validation:MaxLength=255
	Ref string `json:"ref,omitempty"`
}
