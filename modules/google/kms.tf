# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

# ktiro's application-level envelope encryption (docs/adr/0006): a Cloud KMS
# key ring with one key per tenant, the tenant's KEK. ktiro wraps each
# subject's DEK with it (internal/crypto), so the database never holds a
# usable key. All of it exists only when var.encryption is set.
#
# The ktiro server's Kubernetes service account, ktiro/ktiro
# (manifests/common/resourceset.yaml), may use each tenant key and nothing
# else. Its grants are direct Workload Identity Federation grants to the KSA's
# principal (local.members.ktiro), with no Google service account, and they
# sit on the keys, never on the key ring or the project:
#
#   - roles/cloudkms.cryptoKeyEncrypterDecrypter wraps and unwraps DEKs.
#   - roles/cloudkms.viewer lets the rewrap job read the key's primary
#     version (GetCryptoKey), so it can tell when the key rotated.

locals {
  # the for_each toggle for the singletons below
  encryption = toset(var.encryption != null ? ["true"] : [])

  kms_project = var.encryption != null ? coalesce(var.encryption.project, var.cluster.project) : null

  # no keys without the key ring (the tenants validation also refuses this)
  tenant_keys = var.encryption != null ? var.tenants : {}
}

resource "google_kms_key_ring" "main" {
  for_each = local.encryption

  project  = local.kms_project
  name     = var.encryption.key_ring
  location = var.encryption.location
}

resource "google_kms_crypto_key" "tenant" {
  for_each = local.tenant_keys

  name            = "tenant-${each.key}"
  key_ring        = google_kms_key_ring.main["true"].id
  purpose         = "ENCRYPT_DECRYPT"
  rotation_period = coalesce(each.value.rotation_period, var.encryption.rotation_period)

  version_template {
    algorithm        = "GOOGLE_SYMMETRIC_ENCRYPTION"
    protection_level = var.encryption.protection_level
  }

  labels = {
    "app-kubernetes-io-name" = "ktiro"
    "ktiro-tenant"           = each.key
  }

  # Destroying a tenant's KEK crypto-shreds every subject of that tenant.
  # Retire a tenant deliberately: drop this guard in a reviewed change, or
  # forget the key with a removed block and destroy it by hand.
  lifecycle {
    prevent_destroy = true
  }
}

resource "google_kms_crypto_key_iam_member" "encrypter_decrypter" {
  for_each = google_kms_crypto_key.tenant

  crypto_key_id = each.value.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = local.members.ktiro
}

resource "google_kms_crypto_key_iam_member" "version_reader" {
  for_each = google_kms_crypto_key.tenant

  crypto_key_id = each.value.id
  role          = "roles/cloudkms.viewer"
  member        = local.members.ktiro
}
