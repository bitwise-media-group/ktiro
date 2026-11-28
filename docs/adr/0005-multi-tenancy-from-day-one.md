# 0005. Multi-tenancy from day one

- **Status:** Accepted
- **Date:** 2026-11-28

## Context

ktiro has one tenant today: bitwise-media-group, building the product ktiro. The prototype already shows onboarding a
tenant (`ui/src/views/Setup.tsx`), and the system is meant to serve more than one organisation.

Tenancy touches almost every layer: every table and query, every agent session, every token the agent gateway accepts,
every GitHub call and every encryption key. Adding it once data and code exist means revisiting all of them.

In patchy's [agent runtime decision record][agent-runtime], agentgateway checks a per-session `actorJwt` against
Substrate's JWKS, including its audience, and refuses a token with the wrong one.

## Decision

**ktiro is multi-tenant from the first commit,** even with one tenant. A tenant is declared by a `Tenant` resource
(`api/v1alpha1`) carrying its forge installation, its KMS key reference, its policy repository references and its
template channels.

Each tenant gets:

| Isolation     | Per tenant                                                                                                       |
| ------------- | ---------------------------------------------------------------------------------------------------------------- |
| Kubernetes    | its own namespace, in which its agents run (M4)                                                                  |
| PostgreSQL    | `tenant_id` on every tenant-owned row, enforced by row-level security                                            |
| Forge         | its own installation of the ktiro GitHub App                                                                     |
| Agent gateway | its own agentgateway audience on the session token                                                               |
| Keys          | its own KEK ([0006](0006-application-level-envelope-encryption.md))                                              |
| Records       | its own `ktiro-intents` and `ktiro-agents` repositories ([0003](0003-git-is-the-source-of-truth-for-records.md)) |

**Row-level security.** The application connects as a non-owner role with `FORCE ROW LEVEL SECURITY`
([0004](0004-postgresql-runtime-state-minimal-crds.md)). `WithTenant(ctx)` in `internal/store` sets `ktiro.tenant` on
the session, and the policies compare `tenant_id` with it.

**The database is shared.** Tenants share the install's database; they are separated by row-level security, not by
database ([0004](0004-postgresql-runtime-state-minimal-crds.md)).

**The only tenant today** is bitwise-media-group, with the product ktiro.

How the audience is named and checked, and how OIDC sign-in maps a person to a tenant, are decided in M4 and M6.

## Consequences

### Positive

- No retrofit. Each later milestone builds on tenant boundaries that already exist.
- Isolation is tested from the start: in M3, a cross-tenant query must be blocked by RLS.
- A session token minted for one tenant is refused on another tenant's routes, and a GitHub token reaches only that
  tenant's organisation.

### Negative

- Every query, background job and test carries a tenant context, which is overhead while there is one tenant.
- In the shared database, row-level security is the boundary. A bug in how a connection sets `ktiro.tenant` would leak
  across tenants, so the non-owner role, `FORCE ROW LEVEL SECURITY` and the cross-tenant tests are load-bearing.
- Onboarding a tenant needs a GitHub App installation, a KMS key, a namespace and two repositories, which a person has
  to authorise.

### Follow-ups

- M0 `skeleton`: the `Tenant` CRD with controller-gen and envtest.
- M3: RLS policies, `WithTenant(ctx)`, and the per-tenant KMS key in `modules/google`.
- M4: agents in each tenant's namespace, and the per-tenant audience at agentgateway.
- M6: tenant provisioning following the `Setup.tsx` sequence, using the M2 templates.

## Alternatives considered

- **Single-tenant now, tenancy later.** Rejected: it means revisiting every table, query, token and key once there is
  data, which is the costly time to do it.
- **A database per tenant.** Rejected: provisioning and migrating a database for every tenant multiplies the operational
  work, and row-level security on a non-owner role works on CNPG, Cloud SQL and RDS alike.
- **A cluster per tenant.** Rejected: far heavier than the boundary needs. The namespace is already the unit that kagent
  agents run in.
- **One GitHub App installation or one token for every tenant.** Rejected: an installation per tenant scopes each
  short-lived token to that tenant's organisation.

## Links

- patchy's [agent runtime decision record][agent-runtime] (the `actorJwt` and agentgateway's audience check)
- `ui/src/views/Setup.tsx` (the onboarding sequence)
- [0004](0004-postgresql-runtime-state-minimal-crds.md), [0006](0006-application-level-envelope-encryption.md)

[agent-runtime]: https://github.com/bitwise-media-group/patchy/blob/main/docs/concepts/agent-runtime.md
