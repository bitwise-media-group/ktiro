# database-cnpg

The in-cluster database provisioner ([ADR 0004](../../../docs/adr/0004-postgresql-runtime-state-minimal-crds.md)): one
[CloudNativePG](https://cloudnative-pg.io) cluster holding three databases, one each for ktiro, kagent and Substrate,
each with its own owner role, with backups to an object store through the Barman Cloud plugin.

It's a kustomize `Component`, included by `manifests/google`, and **inert by default**. Both of its ResourceSets render
nothing unless the seed sets `KTIRO_DATABASE_PROVIDER=cnpg`, so the same tree serves the demo prototype (no database), a
CNPG install, and a later managed install (Cloud SQL or RDS), and the seed alone decides which.

## What it creates

With `KTIRO_DATABASE_PROVIDER=cnpg`, in the `ktiro` namespace:

| Object                                | Name                                      | Notes                                                                                                                                                                          |
| ------------------------------------- | ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Cluster`                             | `ktiro-db`                                | PostgreSQL 17 from the platform catalog `ClusterImageCatalog/postgresql`; `KTIRO_DATABASE_INSTANCES` instances; TLS required; no superuser access; never pruned                |
| `DatabaseRole`                        | `ktiro-db-<role>`                         | `ktiro_migrator`, `ktiro_app`, `kagent`, `substrate`: `LOGIN`, no `SUPERUSER`, `CREATEDB` or `CREATEROLE`; reclaim policy `retain`                                             |
| `Database`                            | `ktiro-db-ktiro`, `-kagent`, `-substrate` | owners `ktiro_migrator`, `kagent`, `substrate`; reclaim policy `retain`                                                                                                        |
| `Secret` (`kubernetes.io/basic-auth`) | `ktiro-db-<role>`                         | the `-app`-style role Secret CNPG reads: `username` plus the `password` copied from the synced `ktiro-database-<role>`                                                         |
| `ObjectStore`, `ScheduledBackup`      | `ktiro-db-backups`, `ktiro-db-daily`      | only with `KTIRO_DATABASE_BACKUP_BUCKET` set: WAL archiving plus a daily base backup at 03:00 UTC (and one at once); retention `KTIRO_DATABASE_BACKUP_RETENTION`; never pruned |

`<role>` is the role name with `_` turned into `-` (`ktiro-migrator`, `ktiro-app`, `kagent`, `substrate`).

CloudNativePG creates `Secret/ktiro-db-ca` (the server CA; clients read its `ca.crt` key only, never `ca.key`),
`Service/ktiro-db-rw` (the primary), `ktiro-db-ro` and `ktiro-db-r`, and the `ServiceAccount/ktiro-db` the instance pods
and the backup sidecar run as. There's no `ktiro-db-app` or `ktiro-db-superuser` Secret: the bootstrap owner is
`ktiro_migrator`, with the password from its own role Secret, and superuser access is off.

Nothing here is bootstrap SQL. `initdb` only names the first database and its owner, so the `ktiro` database exists
before the migrator connects. The schema, the grants to `ktiro_app` and row-level security are ktiro's own migrations,
which run the same on Cloud SQL and RDS.

## Enabling it

1. **Elect the operator on the cluster.** Add `cloudnative-pg` to the cluster module's `PLATFORM_COMPONENTS` election
   (flux-manifests' [cloudnative-pg](https://oss.bitwisemedia.uk/flux-manifests/components/cloudnative-pg/) component:
   the operator, the Barman Cloud plugin and the `postgresql` image catalog).
2. **Create the password containers.** `modules/google` creates the four Secret Manager containers
   `${SECRET_PREFIX}ktiro-database-<role>` and grants `ktiro/ktiro-secrets` `roles/secretmanager.secretAccessor` on
   them. Add a version to each, out of band, so no password touches terraform state:
   `openssl rand -base64 32 | tr -d '\n' | gcloud secrets versions add <prefix>ktiro-database-<role> --data-file=-`.
3. **Optionally, the backup bucket.** `modules/google` creates the bucket and grants the `ktiro/ktiro-db` principal
   `roles/storage.objectUser` on it (a direct Workload Identity grant; with a Google service account instead, set
   `KTIRO_DATABASE_BACKUP_SERVICE_ACCOUNT` and the annotation follows).
4. **Turn it on in the seed.** `modules/google` publishes `KTIRO_DATABASE_PROVIDER=cnpg` (plus any of the variables
   below) in `ktiro-vars`, and adds `cloudnative-pg` to the seed Kustomization's `depends_on`, so the CRDs exist before
   the first apply.

Until a version exists, a sync and the role Secret that copies it stay failing, and CloudNativePG waits for the
migrator's Secret before it bootstraps. Everything converges once the versions land; nothing has to be re-applied.

## Seed variables

All are optional `ktiro-vars` keys with the defaults shown. The connection keys are the same in every provider mode; a
managed mode sets `HOST` and `ROOT_CA_SECRET` to its own and leaves this component off.

| Key                                       | Default                         | Read by                                                                                                  |
| ----------------------------------------- | ------------------------------- | -------------------------------------------------------------------------------------------------------- |
| `KTIRO_DATABASE_PROVIDER`                 | `none`                          | `none`, `cnpg` (later `cloudsql`, `rds`): gates this component, the password syncs and the server wiring |
| `KTIRO_DATABASE_HOST`                     | `ktiro-db-rw.ktiro.svc`         | the server's `KTIRO_DATABASE_HOST`                                                                       |
| `KTIRO_DATABASE_PORT`                     | `5432`                          | the server's `KTIRO_DATABASE_PORT`                                                                       |
| `KTIRO_DATABASE_NAME`                     | `ktiro`                         | the server's `KTIRO_DATABASE_NAME`                                                                       |
| `KTIRO_DATABASE_SSLMODE`                  | `verify-full`                   | the server's `KTIRO_DATABASE_SSLMODE`                                                                    |
| `KTIRO_DATABASE_AUTH`                     | `password`                      | the server's `KTIRO_DATABASE_AUTH`; anything but `password` mounts no passwords and syncs none           |
| `KTIRO_DATABASE_USER`                     | `ktiro_app`                     | the server's `KTIRO_DATABASE_USER`                                                                       |
| `KTIRO_DATABASE_MIGRATOR_USER`            | `ktiro_migrator`                | the server's `KTIRO_DATABASE_MIGRATOR_USER`                                                              |
| `KTIRO_DATABASE_ROOT_CA_SECRET`           | `ktiro-db-ca`                   | Secret (key `ca.crt`) mounted as `KTIRO_DATABASE_ROOT_CA_FILE`; `none` mounts no CA                      |
| `KTIRO_DATABASE_PASSWORD_SECRET`          | `ktiro-database-ktiro-app`      | Secret (key `password`) mounted as `KTIRO_DATABASE_PASSWORD_FILE`                                        |
| `KTIRO_DATABASE_MIGRATOR_PASSWORD_SECRET` | `ktiro-database-ktiro-migrator` | Secret (key `password`) mounted as `KTIRO_DATABASE_MIGRATOR_PASSWORD_FILE`                               |
| `KTIRO_DATABASE_INSTANCES`                | `3`                             | CNPG: instances; set `1` on a dev cluster (its PDB is then off, so drains aren't blocked)                |
| `KTIRO_DATABASE_STORAGE_SIZE`             | `10Gi`                          | CNPG: each instance's volume                                                                             |
| `KTIRO_DATABASE_STORAGE_CLASS`            | (cluster default)               | CNPG: the volumes' StorageClass                                                                          |
| `KTIRO_DATABASE_BACKUP_BUCKET`            | (empty: no backups)             | CNPG: the bucket name, `gs://<bucket>/` (or `s3://` on aws)                                              |
| `KTIRO_DATABASE_BACKUP_RETENTION`         | `30d`                           | CNPG: the recovery window                                                                                |
| `KTIRO_DATABASE_BACKUP_SERVICE_ACCOUNT`   | (empty: direct grant)           | CNPG on google: a Google service account to annotate `ktiro-db` with                                     |

`OCI_PROVIDER` (from `cluster-vars`) picks the object-store dialect, as it does for the image policy.

Empty is never "off" for a key with a default: `${VAR:=default}` substitutes the default for an empty value too. That's
why `KTIRO_DATABASE_ROOT_CA_SECRET` takes `none`.

## What each component reads

Every component gets the same shape of reference, `{host, port, name, sslmode, rootCA, auth}` plus a user and its
password, and never a CNPG type.

**ktiro** reads environment variables (`store.ConfigFromEnv`), which `manifests/common/resourceset.yaml` fills from the
seed variables of the same names:

| Variable                                | CNPG value                              |
| --------------------------------------- | --------------------------------------- |
| `KTIRO_DATABASE_HOST`                   | `ktiro-db-rw.ktiro.svc`                 |
| `KTIRO_DATABASE_PORT`                   | `5432`                                  |
| `KTIRO_DATABASE_NAME`                   | `ktiro`                                 |
| `KTIRO_DATABASE_SSLMODE`                | `verify-full`                           |
| `KTIRO_DATABASE_ROOT_CA_FILE`           | `/etc/ktiro/database/ca/ca.crt`         |
| `KTIRO_DATABASE_AUTH`                   | `password`                              |
| `KTIRO_DATABASE_USER`                   | `ktiro_app`                             |
| `KTIRO_DATABASE_PASSWORD_FILE`          | `/etc/ktiro/database/app/password`      |
| `KTIRO_DATABASE_MIGRATOR_USER`          | `ktiro_migrator`                        |
| `KTIRO_DATABASE_MIGRATOR_PASSWORD_FILE` | `/etc/ktiro/database/migrator/password` |

`KTIRO_DATABASE_PASSWORD` (inline) is never set: passwords arrive as files, so they never appear in the pod spec.

**kagent and Substrate** get the same fields under their own prefixes, `KAGENT_DATABASE_*` and `SUBSTRATE_DATABASE_*`
(`HOST`, `PORT`, `NAME`, `SSLMODE`, `AUTH`, `USER`, `ROOT_CA_SECRET`, `PASSWORD_SECRET`), as seed variables for their
HelmRelease values, with the secret material as Secret references. The non-secret fields are seed variables, as for
ktiro, because a managed mode fills them from terraform and the charts take them as values. The password and CA are
Secrets, because they must never be in a ConfigMap. Their CNPG values:

| Field             | kagent                   | Substrate                  |
| ----------------- | ------------------------ | -------------------------- |
| `HOST`            | `ktiro-db-rw.ktiro.svc`  | `ktiro-db-rw.ktiro.svc`    |
| `PORT`            | `5432`                   | `5432`                     |
| `NAME`            | `kagent`                 | `substrate`                |
| `SSLMODE`         | `verify-full`            | `verify-full`              |
| `AUTH`            | `password`               | `password`                 |
| `USER`            | `kagent`                 | `substrate`                |
| `ROOT_CA_SECRET`  | `ktiro-db-ca` (`ca.crt`) | `ktiro-db-ca` (`ca.crt`)   |
| `PASSWORD_SECRET` | `ktiro-database-kagent`  | `ktiro-database-substrate` |

Nothing reads these yet: kagent and Substrate arrive in M4, which wires them into their charts. If M4 runs them outside
the `ktiro` namespace, their password Secrets come from the same Secret Manager containers through syncs in their own
namespace, and the CA needs distributing without its key (`ktiro-db-ca` holds both); copying the whole Secret is not an
option.

## Operating it

- **Instances.** Three by default, spread across nodes. A dev cluster sets `KTIRO_DATABASE_INSTANCES=1`.
- **Upgrades.** The platform's catalog decides the PostgreSQL 17 minor. A catalog bump is a rolling switchover; a major
  upgrade is a change to `major` here.
- **Never pruned.** The `Cluster` and the `ObjectStore` carry `fluxcd.controlplane.io/prune: disabled`: switching the
  provider off, or uninstalling ktiro, leaves the database and its archive in place. Retire them by hand.
- **Restores** are a new `Cluster` bootstrapped with `recovery` from the `ktiro-db-backups` store, through the plugin.
- **Pod Security.** The `ktiro` namespace enforces `restricted`; CloudNativePG's instance pods and the Barman sidecar
  run as non-root with every capability dropped, which it admits.
- **Images.** The instance pods run the platform-mirrored PostgreSQL, operator and Barman sidecar images, which
  `verify-ktiro-signature` holds to the platform identity like any other image in the namespace.
