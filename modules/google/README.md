# ktiro on GKE

Installs the ktiro prototype onto a [terraform-google-gke-flux] cluster as a self-contained application, through that
repo's `modules/application`: the seed (`application-ktiro`), the `ktiro-vars` ConfigMap and the pre-created `ktiro`
namespace. By default ktiro holds no cloud identity and no state, so there is nothing else to create. Two optional
inputs add it: `encryption` (a Cloud KMS key per tenant) and `database` (the database passwords' Secret Manager
containers and an optional backup bucket). Every grant either makes is a direct [Workload Identity Federation] grant to
a Kubernetes service account's principal, on the one resource it needs; there is no Google service account and no
`iam.gke.io/gcp-service-account` annotation.

```hcl
module "ktiro" {
  source = "git::https://github.com/bitwise-media-group/ktiro.git//modules/google?ref=<sha>"

  cluster = module.cluster.application_target
}
```

The prototype is served publicly, with no sign-in, at `https://<host>.<PLATFORM_DOMAIN>` (`ktiro` by default). It runs
on demo data only.

| Input                     | Default                                               | What                                                     |
| ------------------------- | ----------------------------------------------------- | -------------------------------------------------------- |
| `cluster`                 | required                                              | the cluster root's `application_target`, verbatim        |
| `host`                    | `ktiro`                                               | the host label (`KTIRO_HOST`)                            |
| `image`                   | `{ channel = "edge", semver = "<1.0.0-0 >=0.0.0-0" }` | which manifests builds the seed follows                  |
| `signed_identity_subject` | this repo's `release.yaml` on `main`                  | the keyless signing identity both images are verified by |
| `extra_vars`              | `{}`                                                  | further `ktiro-vars` keys (not `KTIRO_*`)                |
| `encryption`              | `null` (off)                                          | the KMS key ring for the tenant keys                     |
| `tenants`                 | `{}`                                                  | one KMS key per tenant slug (needs `encryption`)         |
| `database`                | `{ provider = "none" }`                               | the database: provider, CNPG instances, backup bucket    |

Outputs: `release`, `vars`, `host`, `seed_depends_on`, `key_uris`, `workload_members`, `secrets` and `backup_bucket`.

## Encryption

ktiro encrypts personal data and tenant secrets in the application ([ADR 0006]): each tenant's KEK is a Cloud KMS key
that wraps the per-subject DEKs. Setting `encryption` creates:

- the key ring `ktiro` in `encryption.location` (in `encryption.project`, or the cluster's project);
- a key `tenant-<slug>` per entry of `tenants`, rotating every `rotation_period` (90 days by default). Keys carry
  `prevent_destroy`: destroying a KEK shreds the whole tenant;
- on each tenant key and nowhere else, `roles/cloudkms.cryptoKeyEncrypterDecrypter` (wrap and unwrap DEKs) and
  `roles/cloudkms.viewer` (read the key's primary version, so the rewrap job sees rotations) for the ktiro server's
  Kubernetes service account `ktiro/ktiro`, as its Workload Identity principal. Nothing is granted on the key ring or
  the project.

```hcl
module "ktiro" {
  source = "git::https://github.com/bitwise-media-group/ktiro.git//modules/google?ref=<sha>"

  cluster    = module.cluster.application_target
  encryption = { location = "europe-west2" }
  tenants    = { "bitwise-media-group" = {} }
}
```

The project needs the Cloud KMS API (`cloudkms.googleapis.com`) enabled. `key_uris` maps each slug to its key's
`gcpkms://projects/…/cryptoKeys/tenant-<slug>` URI, the value of that `Tenant`'s `spec.kms.keyURI`.

## Database

`database` drives the manifests' database wiring ([ADR 0004]; `manifests/components/database-cnpg`). The default,
`provider = "none"`, creates and publishes nothing. `extra_vars` cannot set `KTIRO_*` keys, so the module publishes the
database keys itself, and only when they differ from the defaults the manifests carry:

| Input                     | `ktiro-vars` key               | When published                                    |
| ------------------------- | ------------------------------ | ------------------------------------------------- |
| `database.provider`       | `KTIRO_DATABASE_PROVIDER`      | not `none`; `cnpg` is the only other value so far |
| `database.instances`      | `KTIRO_DATABASE_INSTANCES`     | set (the manifests default to 3; 1 suits dev)     |
| `database.backups.bucket` | `KTIRO_DATABASE_BACKUP_BUCKET` | `database.backups` set                            |

Every other `KTIRO_DATABASE_*` key keeps its manifest default. With `cnpg`, the seed also waits for the `cloudnative-pg`
platform component (`seed_depends_on`), which the cluster must elect in its `PLATFORM_COMPONENTS`.

Any provider but `none` creates the four role-password containers in the cluster's project, named under the cluster's
`secret_prefix` exactly as the manifests' `${SECRET_PREFIX}ktiro-database-<role>`: `ktiro-migrator`, `ktiro-app`,
`kagent` and `substrate`. `ktiro/ktiro-secrets`, which runs the syncs, gets `roles/secretmanager.secretAccessor` on
each. The passwords never touch terraform state: add a version to each container out of band, once, after the apply.

```sh
for role in ktiro-migrator ktiro-app kagent substrate; do
  openssl rand -base64 32 | tr -d '\n' |
    gcloud secrets versions add "<secret_prefix>ktiro-database-${role}" --project <project> --data-file=-
done
```

The syncs, and CloudNativePG's bootstrap, wait until the versions exist. Destroying the module destroys the containers
and their versions.

`database.backups = { location = "EU" }` (cnpg only) adds the bucket CloudNativePG archives WAL and daily base backups
to, named `<project>-<cluster name>-ktiro-db-backups` unless `bucket` names it. It has uniform access, public access
prevention and versioning, and terraform never force-destroys it. Barman deletes backups that fall out of the 30-day
recovery window (`KTIRO_DATABASE_BACKUP_RETENTION`'s default); versioning keeps each deleted object for 30 more days,
after which a lifecycle rule removes it. No rule deletes live objects by age. The CNPG cluster's own service account,
`ktiro/ktiro-db`, gets `roles/storage.objectUser` and `roles/storage.legacyBucketReader` (the bucket-exists check) on
the bucket alone.

[ADR 0004]: ../../docs/adr/0004-postgresql-runtime-state-minimal-crds.md
[ADR 0006]: ../../docs/adr/0006-application-level-envelope-encryption.md
[Workload Identity Federation]: https://cloud.google.com/kubernetes-engine/docs/concepts/workload-identity
[terraform-google-gke-flux]: https://github.com/bitwise-media-group/terraform-google-gke-flux
