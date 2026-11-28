// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// +kubebuilder:object:generate=true
// +groupName=ktiro.bitwisemedia.uk

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// The api package depends only on apimachinery (no controller-runtime), so the
// CLI, the server and any future external client can import it cheaply.
var (
	// GroupVersion is the group and version used to register these objects.
	GroupVersion = schema.GroupVersion{Group: "ktiro.bitwisemedia.uk", Version: "v1alpha1"}

	// SchemeBuilder collects the functions that register this group-version's
	// types into a scheme.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)

	// AddToScheme adds the types in this group-version to the given scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

// addKnownTypes registers every kind in the group with the scheme.
func addKnownTypes(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion,
		&Tenant{}, &TenantList{},
	)
	metav1.AddToGroupVersion(s, GroupVersion)
	return nil
}
