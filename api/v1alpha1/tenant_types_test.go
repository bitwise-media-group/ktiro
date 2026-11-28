// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package v1alpha1

import (
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
)

func TestNamespaceName(t *testing.T) {
	tests := []struct {
		name string
		spec TenantSpec
		want string
	}{
		{"derived from slug", TenantSpec{Slug: "acme"}, "ktiro-tenant-acme"},
		{"explicit namespace wins", TenantSpec{Slug: "acme", Namespace: "acme-prod"}, "acme-prod"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tn := &Tenant{Spec: tt.spec}
			if got := tn.NamespaceName(); got != tt.want {
				t.Errorf("NamespaceName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAddToScheme(t *testing.T) {
	s := runtime.NewScheme()
	if err := AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	for _, kind := range []string{"Tenant", "TenantList"} {
		if !s.Recognizes(GroupVersion.WithKind(kind)) {
			t.Errorf("scheme does not recognise %s", kind)
		}
	}
}
