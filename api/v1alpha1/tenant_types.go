// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TenantNamespacePrefix prefixes a tenant's slug to name its namespace when
// spec.namespace is unset.
const TenantNamespacePrefix = "ktiro-tenant-"

// ForgeType identifies the forge family a tenant's repositories live on.
// +kubebuilder:validation:Enum=github
type ForgeType string

// Forge types.
const (
	ForgeTypeGitHub ForgeType = "github"
)

// KMSProvider names the key-management service holding a tenant's KEK. The
// values are the gocloud.dev secrets URL schemes, so keyURI starts with the
// provider followed by "://".
// +kubebuilder:validation:Enum=gcpkms;awskms
type KMSProvider string

// KMS providers.
const (
	KMSProviderGCP KMSProvider = "gcpkms"
	KMSProviderAWS KMSProvider = "awskms"
)

// TemplateChannel is a template release channel: edge carries every release
// as it is published, stable only promoted ones.
// +kubebuilder:validation:Enum=edge;stable
type TemplateChannel string

// Template channels.
const (
	TemplateChannelEdge   TemplateChannel = "edge"
	TemplateChannelStable TemplateChannel = "stable"
)

// TenantForge is the forge installation ktiro acts through for a tenant:
// cloning, pushing, opening and merging pull requests.
type TenantForge struct {
	// Type is the forge family.
	Type ForgeType `json:"type"`
	// Org is the organisation (GitHub: the organisation login) the tenant's
	// repositories live in.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=39
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9]([-A-Za-z0-9]*[A-Za-z0-9])?$`
	Org string `json:"org"`
	// AppInstallationID is the ktiro GitHub App's installation id on Org.
	// Each tenant has its own installation, so a token minted for one tenant
	// can never reach another's repositories.
	// +kubebuilder:validation:Minimum=1
	AppInstallationID int64 `json:"appInstallationID"`
}

// TenantKMS locates the tenant's key-encryption key (KEK). Every per-subject
// data-encryption key is stored wrapped by it, so deleting a subject's
// wrapped key crypto-shreds that subject, and revoking the KEK shreds the
// tenant.
// +kubebuilder:validation:XValidation:rule="self.keyURI.startsWith(self.provider + '://')",message="keyURI must use the provider's scheme, e.g. gcpkms://projects/p/locations/l/keyRings/ktiro/cryptoKeys/tenant-acme"
type TenantKMS struct {
	// Provider is the key-management service.
	Provider KMSProvider `json:"provider"`
	// KeyURI is the gocloud.dev secrets URL of the KEK, e.g.
	// "gcpkms://projects/p/locations/l/keyRings/ktiro/cryptoKeys/tenant-acme"
	// or "awskms://alias/ktiro-tenant-acme?region=eu-west-2".
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	KeyURI string `json:"keyURI"`
}

// TenantRepositories are the git repositories that are the source of truth
// for a tenant: its records and its agent definitions.
type TenantRepositories struct {
	// Intents holds the tenant's records: intents, plans, human-in-the-loop
	// answers, run reports and policy.
	Intents GitRepository `json:"intents"`
	// Agents holds the tenant's agent definitions, prompts and skills.
	Agents GitRepository `json:"agents"`
}

// TenantTemplates selects how the tenant's repositories follow template
// releases.
type TenantTemplates struct {
	// Channel the tenant's repositories are updated from.
	// +optional
	// +kubebuilder:default=stable
	Channel TemplateChannel `json:"channel,omitempty"`
}

// TenantGateway configures the tenant's agentgateway route.
type TenantGateway struct {
	// Audience is the JWT audience agentgateway requires on the tenant's
	// tokens. It is unique per tenant, so a token minted for one tenant is
	// rejected on every other tenant's route.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=255
	Audience string `json:"audience"`
}

// TenantSpec declares one tenant.
type TenantSpec struct {
	// Slug is the tenant's short, stable identifier. It names the tenant's
	// namespace, KMS key and labels, so it is immutable. At most 50
	// characters, so the derived namespace stays a valid DNS label.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=50
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec.slug is immutable"
	Slug string `json:"slug"`
	// DisplayName is the tenant's human-readable name; empty means the slug.
	// +optional
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName,omitempty"`
	// Products are the products the tenant builds with ktiro, by slug.
	// +optional
	// +listType=set
	// +kubebuilder:validation:MaxItems=64
	// +kubebuilder:validation:items:MinLength=1
	// +kubebuilder:validation:items:MaxLength=63
	// +kubebuilder:validation:items:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Products []string `json:"products,omitempty"`
	// Namespace the tenant's workloads run in. Empty means
	// "ktiro-tenant-<slug>"; the controller resolves it and reports the
	// result in status.namespace. A CRD default cannot be derived from
	// another field, so the default is applied by NamespaceName, not the
	// API server.
	// +optional
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Namespace string `json:"namespace,omitempty"`
	// Forge is the forge installation ktiro acts through.
	Forge TenantForge `json:"forge"`
	// KMS locates the tenant's key-encryption key.
	KMS TenantKMS `json:"kms"`
	// Repositories are the tenant's source-of-truth git repositories.
	Repositories TenantRepositories `json:"repositories"`
	// Templates selects the template release channel.
	// +optional
	// +kubebuilder:default={}
	Templates TenantTemplates `json:"templates,omitempty"`
	// Gateway configures the tenant's agentgateway route.
	Gateway TenantGateway `json:"gateway"`
}

// TenantStatus is the tenant's observed state.
type TenantStatus struct {
	// Conditions of the tenant (Ready, NamespaceReady, Stalled).
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	// ObservedGeneration is the last spec generation acted on.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Namespace is the namespace the controller resolved and provisioned for
	// the tenant.
	// +optional
	Namespace string `json:"namespace,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,categories=ktiro
// +kubebuilder:printcolumn:name="Slug",type=string,JSONPath=`.spec.slug`
// +kubebuilder:printcolumn:name="Namespace",type=string,JSONPath=`.status.namespace`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Tenant is one organisation using ktiro. It is cluster-scoped because it
// owns a namespace. Everything ktiro does for the tenant (its forge
// installation, its encryption key, its record and agent repositories, its
// gateway audience) hangs off this object.
type Tenant struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec TenantSpec `json:"spec"`
	// +optional
	Status TenantStatus `json:"status,omitempty"`
}

// NamespaceName is the namespace the tenant's workloads run in:
// spec.namespace, or "ktiro-tenant-<slug>" when that is unset.
func (t *Tenant) NamespaceName() string {
	if t.Spec.Namespace != "" {
		return t.Spec.Namespace
	}
	return TenantNamespacePrefix + t.Spec.Slug
}

// +kubebuilder:object:root=true

// TenantList contains a list of Tenant.
type TenantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Tenant `json:"items"`
}
