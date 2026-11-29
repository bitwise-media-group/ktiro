# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

variable "cluster" {
  description = <<-EOT
    The cluster to install ktiro onto: pass terraform-google-gke-flux's application_target output verbatim (through
    terraform_remote_state or any other channel). It is handed to that repo's modules/application unchanged, and
    supplies the platform registry the image is published beneath (oci://<platform_registry>/manifests/ktiro) and the
    signing mode (keyless clusters verify the image against signed_identity_subject, KMS-keyed clusters against the
    cosign-pub Secret).
  EOT
  type = object({
    name              = string
    namespace         = string
    platform_registry = string
    tree              = string
    issuer            = optional(string)
    keyed             = bool
    project           = string
    project_number    = string
    workload_pool     = string
    secret_prefix     = string

    location             = optional(string)
    node_locations       = optional(set(string), [])
    node_service_account = optional(string)
  })
  nullable = false

  validation {
    condition     = can(regex("^[a-z0-9-]+-docker\\.pkg\\.dev/[^/]+/[^/]+$", var.cluster.platform_registry))
    error_message = "cluster.platform_registry must be an Artifact Registry docker repository prefix: <location>-docker.pkg.dev/<project>/<repository> (is this a terraform-google-gke-flux application_target?)."
  }
}

variable "host" {
  description = <<-EOT
    The label ktiro is served under, published as KTIRO_HOST: the prototype is https://<host>.<PLATFORM_DOMAIN>, on the
    platform gateway's wildcard listener and certificate, and public (no sign-in). An RFC-1035 label.
  EOT
  type        = string
  nullable    = false
  default     = "ktiro"

  validation {
    condition     = can(regex("^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$", var.host))
    error_message = "host must be an RFC-1035 label: lowercase letters, digits and hyphens, starting with a letter, at most 63 characters."
  }
}

variable "image" {
  description = <<-EOT
    Which builds of the manifests image (oci://<cluster.platform_registry>/manifests/ktiro) the seed follows, passed
    straight through to the cluster module's modules/application image (semver and channel only). The default follows
    the edge channel below 1.0.0, so every push to main reaches the cluster.
      - semver: the tag range; with channel edge it needs a pre-release bound (^0.1.0-0). A range matching no tag
        prunes the application.
      - channel: edge or stable. edge follows the newest <version>-edge.<yyyymmddhhmmss>.g<commit> build; stable
        follows the newest vX.Y.Z and takes no semver.
  EOT
  type = object({
    semver  = optional(string)
    channel = optional(string)
  })
  nullable = false
  default  = { channel = "edge", semver = "<1.0.0-0 >=0.0.0-0" }
}

variable "signed_identity_subject" {
  description = <<-EOT
    Fulcio certificate-subject regexp (keyless cosign) of the workflow that signs this repo's builds: the seed's verify
    subject for the manifests image, and KTIRO_IMAGE_SUBJECT, which the image's own verify-ktiro-signature policy holds
    the server image to. This repo's release.yaml on main by default. Ignored on KMS-keyed clusters (cluster.keyed),
    which verify both against the signing key instead.
  EOT
  type        = string
  nullable    = false
  default     = "^https://github\\.com/bitwise-media-group/ktiro/\\.github/workflows/release\\.yaml@refs/heads/main$"
}

variable "extra_vars" {
  description = <<-EOT
    Further ktiro-vars keys merged beside the ones this module owns. Keys must be SCREAMING_SNAKE_CASE and must not be
    one of this module's own keys (KTIRO_*): set those through their own inputs.
  EOT
  type        = map(string)
  nullable    = false
  default     = {}

  validation {
    condition     = alltrue([for key in keys(var.extra_vars) : can(regex("^[A-Z][A-Z0-9_]*$", key))])
    error_message = "extra_vars must use SCREAMING_SNAKE_CASE keys (^[A-Z][A-Z0-9_]*$), the shape flux substitution reads."
  }

  validation {
    condition     = alltrue([for key in keys(var.extra_vars) : !startswith(key, "KTIRO_")])
    error_message = "extra_vars must not set a key this module owns (KTIRO_*) - use its input instead."
  }
}

variable "encryption" {
  description = <<-EOT
    Turns on ktiro's application-level encryption (docs/adr/0006): a Cloud KMS key ring holding one key per tenant
    (var.tenants), each usable by the ktiro server's Kubernetes service account ktiro/ktiro through a direct Workload
    Identity Federation grant on that key, and by nothing else. Null, the default, creates none of it, so callers that
    predate encryption plan no change. The project needs the Cloud KMS API enabled.
      - location: the key ring's Cloud KMS location, a region (europe-west2) or multi-region (europe).
      - project: the project the key ring lives in; null means cluster.project.
      - key_ring: the key ring's name. Cloud KMS never deletes a key ring, so the name is taken for good.
      - rotation_period: each key's automatic rotation period, whole seconds with an s suffix, at least a day
        (86400s); 90 days by default. ktiro's rewrap job follows the rotation (internal/crypto).
      - protection_level: SOFTWARE or HSM.
  EOT
  type = object({
    location         = string
    project          = optional(string)
    key_ring         = optional(string, "ktiro")
    rotation_period  = optional(string, "7776000s")
    protection_level = optional(string, "SOFTWARE")
  })
  default = null

  validation {
    condition     = var.encryption == null ? true : can(regex("^[a-z][a-z0-9-]*[a-z0-9]$", var.encryption.location))
    error_message = "encryption.location must be a Cloud KMS location such as europe-west2 or europe."
  }

  validation {
    condition     = var.encryption == null ? true : can(regex("^[a-zA-Z0-9_-]{1,63}$", var.encryption.key_ring))
    error_message = "encryption.key_ring must be 1 to 63 letters, digits, underscores or hyphens."
  }

  validation {
    condition     = var.encryption == null ? true : (can(regex("^[0-9]+s$", var.encryption.rotation_period)) ? tonumber(trimsuffix(var.encryption.rotation_period, "s")) >= 86400 : false)
    error_message = "encryption.rotation_period must be whole seconds with an s suffix, at least 86400s (a day)."
  }

  validation {
    condition     = var.encryption == null ? true : contains(["SOFTWARE", "HSM"], var.encryption.protection_level)
    error_message = "encryption.protection_level must be SOFTWARE or HSM."
  }
}

variable "tenants" {
  description = <<-EOT
    ktiro's tenants, keyed by slug (the Tenant resource's spec.slug): each gets a Cloud KMS key tenant-<slug> in the
    key ring, its KEK, whose gcpkms:// URI (output key_uris) goes in the Tenant's spec.kms.keyURI. Needs encryption.
    A tenant's key cannot be destroyed by dropping it here (prevent_destroy): destroying a KEK shreds the tenant.
      - rotation_period: overrides encryption.rotation_period for this tenant's key.
  EOT
  type = map(object({
    rotation_period = optional(string)
  }))
  nullable = false
  default  = {}

  validation {
    condition     = alltrue([for slug in keys(var.tenants) : can(regex("^[a-z0-9]([-a-z0-9]{0,48}[a-z0-9])?$", slug))])
    error_message = "tenants must be keyed by tenant slug: at most 50 lowercase letters, digits and hyphens, not starting or ending with a hyphen."
  }

  validation {
    condition = alltrue([
      for tenant in values(var.tenants) :
      tenant.rotation_period == null ? true : (can(regex("^[0-9]+s$", tenant.rotation_period)) ? tonumber(trimsuffix(tenant.rotation_period, "s")) >= 86400 : false)
    ])
    error_message = "tenants[*].rotation_period must be whole seconds with an s suffix, at least 86400s (a day)."
  }

  validation {
    condition     = length(var.tenants) == 0 || var.encryption != null
    error_message = "tenants need encryption: set var.encryption to create the key ring their keys live in."
  }
}

variable "database" {
  description = <<-EOT
    ktiro's database (docs/adr/0004), published to the manifests as KTIRO_DATABASE_* keys in ktiro-vars (extra_vars
    cannot set KTIRO_* keys). The default, provider none, creates and publishes nothing, so callers without a database
    plan no change; every other KTIRO_DATABASE_* key keeps the default the manifests carry.
      - provider: none (no database) or cnpg (the in-cluster CloudNativePG cluster of the manifests' database-cnpg
        component; the cluster must elect the cloudnative-pg platform component, which the seed then depends on).
        Anything but none also creates the four password containers <cluster.secret_prefix>ktiro-database-<role> in
        cluster.project, readable by ktiro/ktiro-secrets, and publishes KTIRO_DATABASE_PROVIDER.
      - instances: CNPG instances (KTIRO_DATABASE_INSTANCES); null keeps the manifests' 3. 1 suits a dev cluster.
      - backups: a backup bucket (KTIRO_DATABASE_BACKUP_BUCKET) the CNPG cluster's ktiro/ktiro-db writes; null, no
        backups. location is the bucket's location; bucket its name, null meaning
        <cluster.project>-<cluster.name>-ktiro-db-backups.
  EOT
  type = object({
    provider  = optional(string, "none")
    instances = optional(number)
    backups = optional(object({
      location = string
      bucket   = optional(string)
    }))
  })
  nullable = false
  default  = {}

  validation {
    condition     = contains(["none", "cnpg"], var.database.provider)
    error_message = "database.provider must be none or cnpg."
  }

  validation {
    condition     = var.database.instances == null ? true : (floor(var.database.instances) == var.database.instances && var.database.instances >= 1 && var.database.instances <= 9)
    error_message = "database.instances must be a whole number from 1 to 9."
  }

  validation {
    condition     = var.database.backups == null || var.database.provider == "cnpg"
    error_message = "database.backups are the CNPG cluster's: they need database.provider cnpg."
  }

  validation {
    condition     = var.database.instances == null || var.database.provider == "cnpg"
    error_message = "database.instances sizes the CNPG cluster: it needs database.provider cnpg."
  }
}
