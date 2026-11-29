# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

# Plan-time contract tests for the encryption resources, with mocked google
# and helm providers: off by default, one key per tenant with a rotation
# period, IAM on the keys (to the ktiro/ktiro Workload Identity principal)
# and nothing broader, the output shapes the Tenant resource reads, and the
# input guards.

mock_provider "google" {}

mock_provider "helm" {}

# Resource ids are computed, so they are fixed here to compare bindings with
# the keys they target at plan time.
override_resource {
  target          = google_kms_key_ring.main["true"]
  override_during = plan
  values = {
    id = "projects/ci-test-project/locations/europe-west2/keyRings/ktiro"
  }
}

override_resource {
  target          = google_kms_crypto_key.tenant["acme"]
  override_during = plan
  values = {
    id = "projects/ci-test-project/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-acme"
  }
}

override_resource {
  target          = google_kms_crypto_key.tenant["bitwise-media-group"]
  override_during = plan
  values = {
    id = "projects/ci-test-project/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-bitwise-media-group"
  }
}

variables {
  # terraform-google-gke-flux's application_target, as a cluster root exports it
  cluster = {
    name              = "ci-test"
    namespace         = "flux-system"
    platform_registry = "us-central1-docker.pkg.dev/ci-test-project/platform"
    tree              = "google"
    issuer            = "^https://token\\.actions\\.githubusercontent\\.com$"
    keyed             = false
    project           = "ci-test-project"
    project_number    = "111111111111"
    workload_pool     = "ci-test-project.svc.id.goog"
    secret_prefix     = "ci-test-"
  }

  encryption = {
    location = "europe-west2"
  }

  tenants = {
    acme                  = {}
    "bitwise-media-group" = { rotation_period = "2592000s" }
  }
}

run "off_by_default" {
  command = plan

  variables {
    encryption = null
    tenants    = {}
  }

  assert {
    condition     = length(google_kms_key_ring.main) == 0 && length(google_kms_crypto_key.tenant) == 0
    error_message = "without encryption there is no key ring and no key"
  }

  assert {
    condition     = length(google_kms_crypto_key_iam_member.encrypter_decrypter) == 0 && length(google_kms_crypto_key_iam_member.version_reader) == 0
    error_message = "without encryption ktiro is granted nothing"
  }

  assert {
    condition     = output.key_uris == {} && length(output.workload_members) == 0
    error_message = "without encryption the outputs are empty"
  }
}

run "one_key_per_tenant" {
  command = plan

  assert {
    condition     = google_kms_key_ring.main["true"].name == "ktiro" && google_kms_key_ring.main["true"].location == "europe-west2" && google_kms_key_ring.main["true"].project == "ci-test-project"
    error_message = "the key ring is ktiro, in encryption.location and the cluster's project"
  }

  assert {
    condition     = keys(google_kms_crypto_key.tenant) == ["acme", "bitwise-media-group"]
    error_message = "there is exactly one key per tenant"
  }

  assert {
    condition     = google_kms_crypto_key.tenant["acme"].name == "tenant-acme" && google_kms_crypto_key.tenant["bitwise-media-group"].name == "tenant-bitwise-media-group"
    error_message = "each key is named tenant-<slug>"
  }

  assert {
    condition = alltrue([
      for key in google_kms_crypto_key.tenant :
      key.key_ring == google_kms_key_ring.main["true"].id && key.purpose == "ENCRYPT_DECRYPT" && key.version_template[0].protection_level == "SOFTWARE"
    ])
    error_message = "every key is a symmetric encryption key in the ktiro key ring"
  }
}

run "rotation_period" {
  command = plan

  assert {
    condition     = google_kms_crypto_key.tenant["acme"].rotation_period == "7776000s"
    error_message = "a key rotates every 90 days by default"
  }

  assert {
    condition     = google_kms_crypto_key.tenant["bitwise-media-group"].rotation_period == "2592000s"
    error_message = "a tenant's rotation_period overrides the default"
  }

  assert {
    condition     = alltrue([for key in google_kms_crypto_key.tenant : key.rotation_period != null && key.rotation_period != ""])
    error_message = "every key has a rotation period"
  }
}

run "iam_on_each_key_only" {
  command = plan

  assert {
    condition = alltrue([
      for slug, binding in google_kms_crypto_key_iam_member.encrypter_decrypter :
      binding.crypto_key_id == google_kms_crypto_key.tenant[slug].id && binding.role == "roles/cloudkms.cryptoKeyEncrypterDecrypter" && binding.member == "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro"
    ])
    error_message = "ktiro's service account may encrypt and decrypt with each tenant key, bound on that key"
  }

  assert {
    condition = alltrue([
      for slug, binding in google_kms_crypto_key_iam_member.version_reader :
      binding.crypto_key_id == google_kms_crypto_key.tenant[slug].id && binding.role == "roles/cloudkms.viewer" && binding.member == "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro"
    ])
    error_message = "ktiro's service account may read each tenant key's primary version, bound on that key"
  }

  assert {
    condition     = keys(google_kms_crypto_key_iam_member.encrypter_decrypter) == keys(google_kms_crypto_key.tenant) && keys(google_kms_crypto_key_iam_member.version_reader) == keys(google_kms_crypto_key.tenant)
    error_message = "there is one binding of each role per tenant key and no other"
  }

  assert {
    condition = alltrue([
      for binding in concat(values(google_kms_crypto_key_iam_member.encrypter_decrypter), values(google_kms_crypto_key_iam_member.version_reader)) :
      binding.crypto_key_id != google_kms_key_ring.main["true"].id && startswith(binding.crypto_key_id, "${google_kms_key_ring.main["true"].id}/cryptoKeys/tenant-")
    ])
    error_message = "every binding targets a tenant key, never the key ring"
  }
}

run "workload_principal" {
  command = plan

  assert {
    condition     = output.workload_members == tomap({ ktiro = "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro" })
    error_message = "the tenant keys are granted to the ktiro/ktiro direct Workload Identity principal alone"
  }
}

run "outputs" {
  command = plan

  assert {
    condition     = output.key_uris["acme"] == "gcpkms://projects/ci-test-project/locations/europe-west2/keyRings/ktiro/cryptoKeys/tenant-acme"
    error_message = "key_uris holds the gocloud gcpkms:// URI of each tenant's key"
  }

  assert {
    condition     = alltrue([for uri in values(output.key_uris) : can(regex("^gcpkms://projects/[^/]+/locations/[^/]+/keyRings/[^/]+/cryptoKeys/tenant-[a-z0-9-]+$", uri))])
    error_message = "every key URI has the form the Tenant resource's spec.kms.keyURI takes"
  }

  assert {
    condition     = toset(keys(output.key_uris)) == toset(["acme", "bitwise-media-group"])
    error_message = "key_uris is keyed by tenant slug"
  }

}

run "kms_project" {
  command = plan

  variables {
    encryption = {
      location = "europe"
      project  = "ci-kms-project"
      key_ring = "ktiro-ci"
    }
  }

  assert {
    condition     = google_kms_key_ring.main["true"].project == "ci-kms-project"
    error_message = "the key ring follows encryption.project"
  }

  assert {
    condition     = output.key_uris["acme"] == "gcpkms://projects/ci-kms-project/locations/europe/keyRings/ktiro-ci/cryptoKeys/tenant-acme"
    error_message = "the key URIs follow the key ring's project, location and name"
  }
}

run "rejects_tenants_without_encryption" {
  command = plan

  variables {
    encryption = null
  }

  expect_failures = [var.tenants]
}

run "rejects_bad_slug" {
  command = plan

  variables {
    tenants = { "Not_A_Slug" = {} }
  }

  expect_failures = [var.tenants]
}

run "rejects_short_rotation" {
  command = plan

  variables {
    encryption = {
      location        = "europe-west2"
      rotation_period = "3600s"
    }
  }

  expect_failures = [var.encryption]
}

run "rejects_bad_tenant_rotation" {
  command = plan

  variables {
    tenants = { acme = { rotation_period = "90d" } }
  }

  expect_failures = [var.tenants]
}
