# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

# ktiro, the software-factory prototype, on Google Cloud, installed onto a
# terraform-google-gke-flux cluster as a self-contained application: the
# cluster root never learns ktiro exists. A root holding the cluster's
# application_target composes it:
#
#   module "ktiro" {
#     source  = ".../ktiro//modules/google"
#     cluster = module.cluster.application_target
#   }
#
# Through the cluster module's modules/application it installs the
# cluster-facing half: the seed (application-ktiro), the ktiro-vars ConfigMap
# and the pre-created ktiro namespace. It is public by design: the prototype
# runs on demo data only, so there is no dex client.
#
# By default ktiro holds no cloud identity and no state - the page is baked
# into its image - and that is all. Two optional inputs give it both, each
# through direct Workload Identity Federation grants to a Kubernetes service
# account's principal (local.members), never a Google service account:
#
#   - encryption and tenants (kms.tf): a Cloud KMS key per tenant, used by
#     ktiro/ktiro.
#   - database (database.tf): the Secret Manager containers of the database
#     role passwords, read by ktiro/ktiro-secrets, and optionally a backup
#     bucket written by the CNPG cluster's ktiro/ktiro-db; plus the
#     KTIRO_DATABASE_* keys and the cloudnative-pg dependency on the seed.

locals {
  # Direct Workload Identity Federation principals, by Kubernetes service
  # account: each is granted on the one resource it needs, by IAM on that
  # resource.
  wi_prefix = "principal://iam.googleapis.com/projects/${var.cluster.project_number}/locations/global/workloadIdentityPools/${var.cluster.workload_pool}/subject"
  members = {
    ktiro         = "${local.wi_prefix}/ns/ktiro/sa/ktiro"
    ktiro-secrets = "${local.wi_prefix}/ns/ktiro/sa/ktiro-secrets"
    ktiro-db      = "${local.wi_prefix}/ns/ktiro/sa/ktiro-db"
  }

  seed_depends_on = toset(concat(["kyverno-policies"], local.cnpg ? ["cloudnative-pg"] : []))

  # The application's own ConfigMap (ktiro-vars), substituted into the
  # manifests alongside cluster-vars. The first two keys always, so the
  # manifests read them bare; the database keys only when set away from the
  # defaults the manifests carry (${VAR:=default}), so a caller without a
  # database publishes exactly what it did before.
  vars = merge(
    {
      KTIRO_HOST          = var.host
      KTIRO_IMAGE_SUBJECT = var.signed_identity_subject
    },
    local.database_vars,
  )
}

module "application" {
  source = "git::https://github.com/bitwise-media-group/terraform-google-gke-flux.git//modules/application?ref=ddc4be2df68bf7e24f59d7bb646e5a440a79b204"

  name    = "ktiro"
  cluster = var.cluster

  image = {
    url     = "oci://${var.cluster.platform_registry}/manifests/ktiro"
    semver  = var.image.semver
    channel = var.image.channel
    # the image's per-cloud tree sits at its root (./google)
    path = "./${var.cluster.tree}"
    # kyverno-policies before the image policy and its exception, and with
    # database.provider cnpg the cloudnative-pg platform component (its CRDs)
    # before the database-cnpg kinds
    depends_on = local.seed_depends_on
    # keyless clusters pin this repo's publish identity; KMS-keyed clusters
    # verify against the cosign-pub Secret instead
    verify = {
      subject = var.cluster.keyed ? null : var.signed_identity_subject
      keyed   = var.cluster.keyed
    }
  }

  vars       = merge(var.extra_vars, local.vars)
  namespaces = ["ktiro"]
}
