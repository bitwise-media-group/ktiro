// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

package v1alpha1_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	ktirov1 "github.com/bitwise-media-group/ktiro/api/v1alpha1"
)

// startEnv boots an envtest API server with the generated CRDs installed and
// returns a client against it. Skipped without KUBEBUILDER_ASSETS (see
// hack/envtest.sh).
func startEnv(t *testing.T) client.Client {
	t.Helper()
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS not set; skipping envtest schema smoke")
	}
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{"../../manifests/crds"},
		ErrorIfCRDPathMissing: true,
	}
	cfg, err := env.Start()
	if err != nil {
		t.Fatalf("start envtest: %v", err)
	}
	t.Cleanup(func() {
		if err := env.Stop(); err != nil {
			t.Errorf("stop envtest: %v", err)
		}
	})
	scheme := runtime.NewScheme()
	if err := ktirov1.AddToScheme(scheme); err != nil {
		t.Fatalf("add scheme: %v", err)
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatalf("build client: %v", err)
	}
	return c
}

// wantInvalid asserts err is the API server's Invalid rejection and that its
// message names the expected cause, so a case cannot pass on the wrong error.
func wantInvalid(t *testing.T, what string, err error, cause string) {
	t.Helper()
	switch {
	case err == nil:
		t.Errorf("%s = nil, want a rejection mentioning %q", what, cause)
	case !apierrors.IsInvalid(err):
		t.Errorf("%s = %v, want an Invalid rejection", what, err)
	case !strings.Contains(err.Error(), cause):
		t.Errorf("%s = %v, want it to mention %q", what, err, cause)
	}
}

// validTenant is a Tenant the schema accepts; each case mutates one field.
func validTenant(name string) *ktirov1.Tenant {
	return &ktirov1.Tenant{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: ktirov1.TenantSpec{
			Slug:        name,
			DisplayName: "Acme Ltd",
			Products:    []string{"ktiro"},
			Forge: ktirov1.TenantForge{
				Type:              ktirov1.ForgeTypeGitHub,
				Org:               "acme",
				AppInstallationID: 12345678,
			},
			KMS: ktirov1.TenantKMS{
				Provider: ktirov1.KMSProviderGCP,
				KeyURI:   "gcpkms://projects/p/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-" + name,
			},
			Repositories: ktirov1.TenantRepositories{
				Intents: ktirov1.GitRepository{URL: "https://github.com/acme/ktiro-intents", Ref: "main"},
				Agents:  ktirov1.GitRepository{URL: "https://github.com/acme/ktiro-agents"},
			},
			Gateway: ktirov1.TenantGateway{Audience: "ktiro-tenant-" + name},
		},
	}
}

func TestSchemaValidation(t *testing.T) {
	c := startEnv(t)
	ctx := context.Background()

	t.Run("valid tenant is accepted with defaults applied", func(t *testing.T) {
		good := validTenant("acme")
		if err := c.Create(ctx, good); err != nil {
			t.Fatalf("Create(valid tenant) = %v, want nil", err)
		}
		got := &ktirov1.Tenant{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(good), got); err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.Spec.Templates.Channel != ktirov1.TemplateChannelStable {
			t.Errorf("spec.templates.channel = %q, want the %q default", got.Spec.Templates.Channel,
				ktirov1.TemplateChannelStable)
		}
		// The namespace default depends on the slug, which a CRD default
		// cannot express; NamespaceName applies it.
		if got.Spec.Namespace != "" {
			t.Errorf("spec.namespace = %q, want it left unset", got.Spec.Namespace)
		}
		if ns := got.NamespaceName(); ns != "ktiro-tenant-acme" {
			t.Errorf("NamespaceName() = %q, want ktiro-tenant-acme", ns)
		}
	})

	t.Run("status subresource accepts conditions", func(t *testing.T) {
		got := &ktirov1.Tenant{}
		if err := c.Get(ctx, client.ObjectKey{Name: "acme"}, got); err != nil {
			t.Fatalf("Get: %v", err)
		}
		got.Status.Namespace = got.NamespaceName()
		got.Status.ObservedGeneration = got.Generation
		got.Status.Conditions = []metav1.Condition{{
			Type: ktirov1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Provisioned",
			LastTransitionTime: metav1.Now(),
		}}
		if err := c.Status().Update(ctx, got); err != nil {
			t.Errorf("Status().Update = %v, want nil", err)
		}
	})

	t.Run("bad slug is rejected", func(t *testing.T) {
		for _, slug := range []string{"Acme", "-acme", "acme_corp", "a.b", ""} {
			bad := validTenant("bad-slug")
			bad.Spec.Slug = slug
			wantInvalid(t, fmt.Sprintf("Create(slug=%q)", slug), c.Create(ctx, bad), "spec.slug")
		}
	})

	t.Run("slug too long for the derived namespace is rejected", func(t *testing.T) {
		bad := validTenant("long-slug")
		bad.Spec.Slug = strings.Repeat("a", 51)
		wantInvalid(t, "Create(51-character slug)", c.Create(ctx, bad), "spec.slug: Too long")
	})

	t.Run("slug mutation is rejected", func(t *testing.T) {
		tn := validTenant("mutable")
		if err := c.Create(ctx, tn); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tn.Spec.Slug = "renamed"
		wantInvalid(t, "Update(spec.slug)", c.Update(ctx, tn), "spec.slug is immutable")
	})

	t.Run("other spec fields stay mutable", func(t *testing.T) {
		tn := &ktirov1.Tenant{}
		if err := c.Get(ctx, client.ObjectKey{Name: "mutable"}, tn); err != nil {
			t.Fatalf("Get: %v", err)
		}
		tn.Spec.DisplayName = "Renamed Ltd"
		tn.Spec.Templates.Channel = ktirov1.TemplateChannelEdge
		if err := c.Update(ctx, tn); err != nil {
			t.Errorf("Update(displayName, channel) = %v, want nil", err)
		}
	})

	t.Run("unknown forge type is rejected", func(t *testing.T) {
		bad := validTenant("gitlab")
		bad.Spec.Forge.Type = "gitlab"
		wantInvalid(t, "Create(forge.type=gitlab)", c.Create(ctx, bad), `spec.forge.type: Unsupported value: "gitlab"`)
	})

	t.Run("unknown kms provider is rejected", func(t *testing.T) {
		bad := validTenant("azure")
		bad.Spec.KMS = ktirov1.TenantKMS{Provider: "azurekeyvault", KeyURI: "azurekeyvault://v.vault.azure.net/keys/k"}
		wantInvalid(t, "Create(kms.provider=azurekeyvault)", c.Create(ctx, bad),
			`spec.kms.provider: Unsupported value: "azurekeyvault"`)
	})

	t.Run("kms keyURI must match the provider", func(t *testing.T) {
		bad := validTenant("mismatch")
		bad.Spec.KMS.Provider = ktirov1.KMSProviderAWS
		wantInvalid(t, "Create(awskms provider with a gcpkms keyURI)", c.Create(ctx, bad),
			"keyURI must use the provider's scheme")
		good := validTenant("aws")
		good.Spec.KMS = ktirov1.TenantKMS{
			Provider: ktirov1.KMSProviderAWS,
			KeyURI:   "awskms://alias/ktiro-tenant-aws?region=eu-west-2",
		}
		if err := c.Create(ctx, good); err != nil {
			t.Errorf("Create(awskms tenant) = %v, want nil", err)
		}
	})

	t.Run("unknown template channel is rejected", func(t *testing.T) {
		bad := validTenant("nightly")
		bad.Spec.Templates.Channel = "nightly"
		wantInvalid(t, "Create(templates.channel=nightly)", c.Create(ctx, bad),
			`spec.templates.channel: Unsupported value: "nightly"`)
	})
}
