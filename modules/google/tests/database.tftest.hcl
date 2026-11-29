# Copyright 2026 BitWise Media Group Ltd
# SPDX-License-Identifier: MIT

# Plan-time contract tests for the database plumbing, with mocked google and
# helm providers: nothing by default (ktiro-vars unchanged), the cnpg opt-in
# (vars, the seed's cloudnative-pg dependency, the four password containers
# and their accessor grants), the optional backup bucket and its grants, and
# the input guards.

mock_provider "google" {}

mock_provider "helm" {}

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
}

run "off_by_default" {
  command = plan

  assert {
    condition     = keys(output.vars) == ["KTIRO_HOST", "KTIRO_IMAGE_SUBJECT"]
    error_message = "without a database ktiro-vars holds only the keys it always did"
  }

  assert {
    condition     = length(google_secret_manager_secret.database) == 0 && length(google_storage_bucket.backups) == 0
    error_message = "without a database there are no password containers and no bucket"
  }

  assert {
    condition     = output.seed_depends_on == toset(["kyverno-policies"])
    error_message = "without cnpg the seed waits only for kyverno-policies"
  }

  assert {
    condition     = output.secrets == {} && output.backup_bucket == null && length(output.workload_members) == 0
    error_message = "without a database the outputs are empty"
  }
}

run "cnpg" {
  command = plan

  variables {
    database = {
      provider  = "cnpg"
      instances = 1
    }
  }

  assert {
    condition     = output.vars.KTIRO_DATABASE_PROVIDER == "cnpg" && output.vars.KTIRO_DATABASE_INSTANCES == "1"
    error_message = "the provider and instance count are published to ktiro-vars"
  }

  assert {
    condition     = !contains(keys(output.vars), "KTIRO_DATABASE_BACKUP_BUCKET")
    error_message = "without backups no bucket key is published (the manifests' empty default means no backups)"
  }

  assert {
    condition     = output.seed_depends_on == toset(["kyverno-policies", "cloudnative-pg"])
    error_message = "with cnpg the seed also waits for the cloudnative-pg platform component"
  }

  assert {
    condition = (
      toset([for secret in google_secret_manager_secret.database : secret.secret_id]) == toset([
        "ci-test-ktiro-database-ktiro-migrator",
        "ci-test-ktiro-database-ktiro-app",
        "ci-test-ktiro-database-kagent",
        "ci-test-ktiro-database-substrate",
      ])
      && alltrue([for secret in google_secret_manager_secret.database : secret.project == "ci-test-project"])
    )
    error_message = "there is one container per database role, named under cluster.secret_prefix in cluster.project"
  }

  assert {
    condition = (
      keys(google_secret_manager_secret_iam_member.database) == keys(google_secret_manager_secret.database)
      && alltrue([
        for role, grant in google_secret_manager_secret_iam_member.database :
        grant.secret_id == google_secret_manager_secret.database[role].secret_id
        && grant.role == "roles/secretmanager.secretAccessor"
        && grant.member == "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro-secrets"
      ])
    )
    error_message = "ktiro/ktiro-secrets may read each container, granted on that container"
  }

  assert {
    condition     = output.secrets["ktiro-app"].secret_id == "ci-test-ktiro-database-ktiro-app" && output.secrets["ktiro-app"].id == "projects/ci-test-project/secrets/ci-test-ktiro-database-ktiro-app"
    error_message = "secrets lists each container's id and secret id"
  }

  assert {
    condition     = length(google_storage_bucket.backups) == 0 && output.workload_members == tomap({ ktiro-secrets = "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro-secrets" })
    error_message = "without backups there is no bucket, and only ktiro-secrets is granted anything"
  }
}

run "backups" {
  command = plan

  variables {
    database = {
      provider = "cnpg"
      backups  = { location = "EU" }
    }
  }

  assert {
    condition     = output.backup_bucket == "ci-test-project-ci-test-ktiro-db-backups" && output.vars.KTIRO_DATABASE_BACKUP_BUCKET == output.backup_bucket
    error_message = "the bucket defaults to <project>-<cluster>-ktiro-db-backups and is published as KTIRO_DATABASE_BACKUP_BUCKET"
  }

  assert {
    condition     = !contains(keys(output.vars), "KTIRO_DATABASE_INSTANCES")
    error_message = "an unset instance count keeps the manifests' default"
  }

  assert {
    condition = (
      google_storage_bucket.backups["true"].uniform_bucket_level_access
      && google_storage_bucket.backups["true"].public_access_prevention == "enforced"
      && google_storage_bucket.backups["true"].versioning[0].enabled
      && !google_storage_bucket.backups["true"].force_destroy
      && google_storage_bucket.backups["true"].location == "EU"
    )
    error_message = "the bucket has uniform access, no public access and versioning, and is never force-destroyed"
  }

  assert {
    condition = anytrue([
      for rule in google_storage_bucket.backups["true"].lifecycle_rule :
      one(rule.action).type == "Delete" && one(rule.condition).days_since_noncurrent_time == 30
    ])
    error_message = "deleted backups are kept for the 30-day retention, then removed"
  }

  assert {
    condition = alltrue([
      for rule in google_storage_bucket.backups["true"].lifecycle_rule :
      one(rule.action).type != "Delete" || one(rule.condition).age == null || one(rule.condition).age == 0
    ])
    error_message = "no rule deletes live objects by age: barman owns the recovery window"
  }

  assert {
    condition = (
      google_storage_bucket_iam_member.backups["true"].role == "roles/storage.objectUser"
      && google_storage_bucket_iam_member.backups_bucket_reader["true"].role == "roles/storage.legacyBucketReader"
      && alltrue([
        for grant in [google_storage_bucket_iam_member.backups["true"], google_storage_bucket_iam_member.backups_bucket_reader["true"]] :
        grant.bucket == "ci-test-project-ci-test-ktiro-db-backups"
        && grant.member == "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro-db"
      ])
    )
    error_message = "the CNPG cluster's ktiro/ktiro-db may use the bucket, granted on the bucket"
  }

  assert {
    condition     = output.workload_members["ktiro-db"] == "principal://iam.googleapis.com/projects/111111111111/locations/global/workloadIdentityPools/ci-test-project.svc.id.goog/subject/ns/ktiro/sa/ktiro-db"
    error_message = "workload_members lists the ktiro-db principal with backups"
  }
}

run "backups_named" {
  command = plan

  variables {
    database = {
      provider = "cnpg"
      backups  = { location = "europe-west2", bucket = "ktiro-db-backups-ci" }
    }
  }

  assert {
    condition     = google_storage_bucket.backups["true"].name == "ktiro-db-backups-ci" && output.vars.KTIRO_DATABASE_BACKUP_BUCKET == "ktiro-db-backups-ci"
    error_message = "database.backups.bucket names the bucket"
  }
}

run "rejects_unknown_provider" {
  command = plan

  variables {
    database = { provider = "postgres" }
  }

  expect_failures = [var.database]
}

run "rejects_backups_without_cnpg" {
  command = plan

  variables {
    database = { backups = { location = "EU" } }
  }

  expect_failures = [var.database]
}

run "rejects_bad_instances" {
  command = plan

  variables {
    database = { provider = "cnpg", instances = 1.5 }
  }

  expect_failures = [var.database]
}

run "rejects_bad_bucket_name" {
  command = plan

  variables {
    database = {
      provider = "cnpg"
      backups  = { location = "EU", bucket = "Not_A_Bucket!" }
    }
  }

  expect_failures = [google_storage_bucket.backups]
}
