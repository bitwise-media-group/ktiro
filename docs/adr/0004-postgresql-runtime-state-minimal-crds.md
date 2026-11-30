# 0004. PostgreSQL for runtime state, minimal CRDs

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

Git holds records ([0003](0003-git-is-the-source-of-truth-for-records.md)). ktiro also has state that is not a decision:
work-in-progress leases, queue positions, agent sessions, the questions waiting for each person, token usage,
notification state, people's profiles, and the commits waiting to go to git. Some of it changes many times a minute;
some of it is personal data that has to be encrypted and erasable per person
([0006](0006-application-level-envelope-encryption.md)).

patchy keeps all of its pipeline state in custom resources on the Kubernetes API. kagent and Agent Substrate both need
PostgreSQL anyway ([agent runtime decision record][agent-runtime]).

The database has to work in-cluster now and on managed services later, on both Google Cloud and AWS, without changing
ktiro's interfaces.

## Decision

**PostgreSQL holds ktiro's runtime state:**

- the projection of git;
- WIP leases, queue positions, sessions and the HIL inbox;
- usage, subjects and their keys (`subjects`, `subject_keys`), and people's profiles;
- the git outbox.

The first tables, in M3, are `tenants`, `subjects`, `subject_keys`, `intents_projection`, `outbox` and `leases`.

**CRDs are kept to what GitOps declares:** `Tenant` (`api/v1alpha1`: the forge installation, the KMS key reference, the
policy repository references and the channels) and kagent's own resources. Nothing else is a custom resource.

### The data placement rule

- **Anything a person or an agent decided goes to git:** the intent, the plan, a gate decision, an answer to a question,
  a run report.
- **Anything that is runtime, high-churn, or personal data goes to PostgreSQL:** leases, queue positions, sessions,
  token usage, notification state, and people's profiles (skills, interests, availability, email).
- **Git refers to people by an opaque subject id.** The UI resolves the id by decrypting the profile from Postgres.

### Pluggable database deployment

Only the in-cluster option is built now:

| Deployment | Provider                          | Provisioned by                           | When                               |
| ---------- | --------------------------------- | ---------------------------------------- | ---------------------------------- |
| In-cluster | CloudNativePG (CNPG)              | manifests: CNPG `Cluster` and `Database` | M3                                 |
| Managed    | Google Cloud SQL, AWS RDS, Aurora | the terraform modules                    | later, possibly after this roadmap |

Four rules keep the choice open.

**One connection contract.** ktiro, kagent and Substrate each get one `database` reference, never a CNPG type:

```text
{host, port, name, sslmode, rootCA, auth}
```

`auth` is one of:

- `cert`: a TLS client certificate whose common name is the role, for the in-cluster CNPG database;
- `gcp-iam`: the cloudsqlconn dialer with Workload Identity;
- `aws-iam`: an RDS IAM auth token minted in pgx's `BeforeConnect`;
- `password`: a password file, for a database that offers none of the above, and for local development.

**No database passwords** (amended 2026-11-30). The in-cluster database authenticates every login by client certificate,
never by password. cert-manager owns the database's CA in the install's namespace, CNPG takes its server, client-CA and
replication certificates from it, and each login gets a client certificate that cert-manager renews. The client's
namespace receives the certificate Secret (its own key and `ca.crt`), never the CA's key. A managed database uses its
cloud's IAM login instead. So no password is ever generated, stored in a secret manager or rotated by hand, and
`sslmode=verify-full` comes with the CA every client already holds.

`internal/store` exposes `Open(ctx, store.Config)` with a `Connector` per auth mode. `cert` and `password` are
implemented; the IAM modes stay stubs until the managed work. Both implemented connectors re-read their files for every
new connection, so a renewal needs no restart. The reference arrives through `KTIRO_DATABASE_*` seed variables,
following [patchy-app-manifests]' seed contract and variables pattern, which the CNPG mode and the later managed modes
both fill. It is not a field on the `Tenant` CRD: the database belongs to the install and every tenant shares it.

**Portable SQL only.** No superuser, no `CREATE EXTENSION` beyond what Cloud SQL and RDS allow, and no CNPG-only
features. Row-level security uses a non-owner application role with `FORCE ROW LEVEL SECURITY`, which works on all
three. Encryption happens in the application, so neither pgcrypto nor a provider's CMEK is load-bearing.

**ktiro runs its own migrations.** goose migrations are embedded in the binary and run at start-up under an advisory
lock, using a separate migrator role. Nothing depends on CNPG bootstrap SQL.

**One database per component.** The provisioner (CNPG `Database` CRs now, terraform later) creates `ktiro`, `kagent` and
`substrate`, each with its own role. All three components read the same kind of connection reference.

## Consequences

### Positive

- kagent and Substrate need PostgreSQL anyway, so ktiro adds a database, not a new kind of system.
- High-churn state stays off the Kubernetes API, and personal data can be encrypted and shredded per subject.
- Moving to Cloud SQL or RDS later fills the same seed variables and adds a connector. No API changes.
- Separate databases and roles per component keep one component's migrations and permissions away from the others'.

### Negative

- ktiro now operates a stateful service, with backups, upgrades and restores.
- Git and the projection can drift. The projection has to be rebuildable from git, and git wins.
- Until the managed work happens, `gcp-iam` and `aws-iam` are stubs that nothing exercises.
- Every client must present a certificate, so a chart that can't mount one needs a post-renderer, and cert-manager is a
  dependency of the in-cluster database.
- Portable SQL rules out some conveniences: extensions the managed services forbid, and anything that needs a superuser.

### Follow-ups

- M3 `pg-platform`: the CloudNativePG operator as a platform component in `flux-manifests`; an optional `database-cnpg`
  component in ktiro's `manifests/` (the `Cluster`, plus `Database` CRs and roles for `ktiro`, `kagent` and
  `substrate`); the `KTIRO_DATABASE_*` seed variables; backups.
- M3 `store`: `store.Config` and the `Connector` interface, the pgx pool, embedded goose migrations, RLS policies and
  `WithTenant(ctx)`, tested on embedded-postgres.
- Later: the `gcp-iam` and `aws-iam` connectors, and Cloud SQL and RDS or Aurora resources in `modules/{google,aws}`.

## Alternatives considered

- **Custom resources for all state, as patchy does.** Rejected: leases, usage and sessions change too often for the
  Kubernetes API to be a good home, and personal data there could be neither encrypted per subject nor queried per
  tenant under row-level security.
- **Putting the database reference on the `Tenant` CRD.** Rejected: the database belongs to the install and every tenant
  shares it.
- **A CNPG-typed reference in the contract.** Rejected: it would tie ktiro, kagent and Substrate to the in-cluster
  option and force an API change to go managed.
- **CNPG bootstrap SQL for schema and roles.** Rejected: it exists only on CNPG. Migrations run by ktiro work on all
  three providers.
- **One shared database for ktiro, kagent and Substrate.** Rejected: each component would share another's roles and
  migration history.

## Links

- patchy's [agent runtime decision record][agent-runtime], for why kagent and Substrate need PostgreSQL
- [patchy-app-manifests] and its seed contract
- [ktiro-app-manifests]' `manifests/` and `modules/google`, where [0010](0010-ktiro-ships-as-an-application-image.md)
  moved them
- [0003](0003-git-is-the-source-of-truth-for-records.md), [0005](0005-multi-tenancy-from-day-one.md),
  [0006](0006-application-level-envelope-encryption.md)

[agent-runtime]: https://github.com/bitwise-media-group/patchy/blob/main/docs/concepts/agent-runtime.md
[ktiro-app-manifests]: https://github.com/bitwise-media-group/ktiro-app-manifests
[patchy-app-manifests]: https://github.com/bitwise-media-group/patchy-app-manifests
