-- Copyright 2026 Bitwise Media Group Ltd.
-- SPDX-License-Identifier: MIT
--
-- The first schema: tenants, subjects and their keys, the intents projection, the git outbox and WIP leases.
--
-- This runs as ktiro_migrator, which owns the database (and so, through pg_database_owner, the public schema) and
-- every object created here. ktiro_app owns nothing and receives only the grants at the end of this file.
-- See docs/adr/0004, 0005 and 0006.

-- +goose Up

-- PostgreSQL 15 already revokes CREATE on public from PUBLIC; repeat it for databases upgraded from older versions so
-- ktiro_app can never create objects.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

-- current_tenant() is the tenant the transaction runs as, from the transaction-local ktiro.tenant setting that
-- store.DB.WithTenant writes. NULLIF matters: once a custom setting has been used on a connection, it reads back as ''
-- rather than NULL after the transaction ends, and ''::uuid would raise. An unset tenant is NULL, and NULL matches no
-- row, so a query without a tenant sees nothing instead of failing.
-- +goose StatementBegin
CREATE FUNCTION current_tenant() RETURNS uuid
    LANGUAGE sql
    STABLE
    PARALLEL SAFE
AS $$
    SELECT NULLIF(current_setting('ktiro.tenant', true), '')::uuid
$$;
-- +goose StatementEnd

-- tenants is the registry of tenants. It is the one table without row-level security: it has no tenant_id of its
-- own, and the application resolves a tenant by slug before any tenant context exists. It holds no tenant data, only
-- the id and slug that the Tenant resource already declares in git, and ktiro_app can only read and insert it.
CREATE TABLE tenants (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- A DNS label: it names the tenant's namespace and its KMS key, ktiro/tenant-<slug>.
    slug       text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    created_at timestamptz NOT NULL DEFAULT now()
);

-- subjects are the people (and the tenant itself, for tenant secrets) that git records refer to by opaque id. The
-- profile is AEAD ciphertext made by internal/crypto under the subject's DEK in subject_keys.
CREATE TABLE subjects (
    -- sub_ followed by a 26-character Crockford base32 ULID.
    id                 text PRIMARY KEY CHECK (id ~ '^sub_[0-9A-HJKMNP-TV-Z]{26}$'),
    tenant_id          uuid NOT NULL REFERENCES tenants (id),
    kind               text NOT NULL CHECK (kind IN ('person', 'tenant')),
    profile_ciphertext bytea,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    -- Set when the subject's DEK is deleted; the profile is cleared at the same time.
    shredded_at        timestamptz,
    -- The target of the composite foreign key from subject_keys, which pins a key to its subject's tenant.
    UNIQUE (tenant_id, id),
    CHECK (shredded_at IS NULL OR profile_ciphertext IS NULL)
);

-- A tenant has at most one subject that stands for the tenant itself.
CREATE UNIQUE INDEX subjects_one_tenant_subject ON subjects (tenant_id) WHERE kind = 'tenant';

-- subject_keys holds each subject's DEK: a Tink keyset wrapped by the tenant's KEK. Deleting the row crypto-shreds
-- the subject.
CREATE TABLE subject_keys (
    tenant_id    uuid NOT NULL,
    subject_id   text PRIMARY KEY,
    kek_uri      text NOT NULL,
    kek_version  text NOT NULL,
    -- The Tink keyset, encrypted by the tenant KEK named by kek_uri at kek_version.
    keyset       bytea NOT NULL,
    -- Bumped on every write so the rewrap and rotate jobs can compare-and-swap instead of losing each other's update.
    generation   bigint NOT NULL DEFAULT 1,
    created_at   timestamptz NOT NULL DEFAULT now(),
    rewrapped_at timestamptz,
    rotated_at   timestamptz,
    FOREIGN KEY (tenant_id, subject_id) REFERENCES subjects (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX subject_keys_kek_version ON subject_keys (tenant_id, kek_version);

-- intents_projection is the queryable projection of intent.md records in the tenant's ktiro-intents repository. Git
-- wins: the projection can be dropped and rebuilt from the commit in repo_commit.
CREATE TABLE intents_projection (
    tenant_id    uuid NOT NULL REFERENCES tenants (id),
    intent_id    text NOT NULL,
    slug         text NOT NULL,
    title        text NOT NULL,
    kind         text NOT NULL,
    importance   text,
    phase        text NOT NULL,
    value_amount numeric,
    repo_commit  text NOT NULL,
    record       jsonb NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, intent_id)
);

CREATE INDEX intents_projection_phase ON intents_projection (tenant_id, phase);

-- outbox holds commits waiting to go to git. A worker claims an entry (state sending), pushes it, and marks it sent,
-- or failed, or pending again with a later not_before for a retry.
CREATE TABLE outbox (
    id          bigserial PRIMARY KEY,
    tenant_id   uuid NOT NULL REFERENCES tenants (id),
    repo        text NOT NULL,
    branch      text NOT NULL,
    message     text NOT NULL,
    files       jsonb NOT NULL,
    state       text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'sending', 'sent', 'failed')),
    attempts    integer NOT NULL DEFAULT 0,
    last_error  text,
    commit_sha  text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    -- The earliest time the entry may be claimed; a retry pushes it into the future.
    not_before  timestamptz NOT NULL DEFAULT now(),
    -- When the current claim was taken. A sending entry whose claim is stale is claimable again.
    claimed_at  timestamptz,
    sent_at     timestamptz,
    CHECK (state <> 'sent' OR (commit_sha IS NOT NULL AND sent_at IS NOT NULL))
);

CREATE INDEX outbox_claimable ON outbox (tenant_id, state, not_before, id) WHERE state IN ('pending', 'sending');

-- leases are the WIP leases: who is working on which phase of an intent, until when.
CREATE TABLE leases (
    tenant_id  uuid NOT NULL REFERENCES tenants (id),
    intent_id  text NOT NULL,
    phase      text NOT NULL,
    holder     text NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, intent_id)
);

-- Row-level security on every tenant table. FORCE makes the policy apply to the owner (ktiro_migrator) as well, so
-- only a superuser or a BYPASSRLS role sees across tenants, and the platform creates neither for ktiro.
ALTER TABLE subjects ENABLE ROW LEVEL SECURITY;
ALTER TABLE subjects FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON subjects
    USING (tenant_id = current_tenant()) WITH CHECK (tenant_id = current_tenant());

ALTER TABLE subject_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE subject_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON subject_keys
    USING (tenant_id = current_tenant()) WITH CHECK (tenant_id = current_tenant());

ALTER TABLE intents_projection ENABLE ROW LEVEL SECURITY;
ALTER TABLE intents_projection FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON intents_projection
    USING (tenant_id = current_tenant()) WITH CHECK (tenant_id = current_tenant());

ALTER TABLE outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON outbox
    USING (tenant_id = current_tenant()) WITH CHECK (tenant_id = current_tenant());

ALTER TABLE leases ENABLE ROW LEVEL SECURITY;
ALTER TABLE leases FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON leases
    USING (tenant_id = current_tenant()) WITH CHECK (tenant_id = current_tenant());

-- Only ktiro_app and the owner (ktiro_migrator, which keeps CONNECT as owner) may connect: PostgreSQL grants CONNECT
-- to PUBLIC by default, so every other LOGIN role on the server could otherwise open a session here. The database is
-- named per install, so the statements are built from current_database().
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO ktiro_app', current_database());
END
$$;
-- +goose StatementEnd

-- Grants to the application role. It owns nothing, so it cannot alter, drop or disable security on any of these.
GRANT USAGE ON SCHEMA public TO ktiro_app;
GRANT EXECUTE ON FUNCTION current_tenant() TO ktiro_app;
GRANT SELECT, INSERT ON tenants TO ktiro_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON subjects, subject_keys, intents_projection, outbox, leases TO ktiro_app;
GRANT USAGE, SELECT ON SEQUENCE outbox_id_seq TO ktiro_app;

-- +goose Down

REVOKE ALL ON SEQUENCE outbox_id_seq FROM ktiro_app;
REVOKE ALL ON tenants, subjects, subject_keys, intents_projection, outbox, leases FROM ktiro_app;
REVOKE ALL ON FUNCTION current_tenant() FROM ktiro_app;
REVOKE USAGE ON SCHEMA public FROM ktiro_app;
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM ktiro_app', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO PUBLIC', current_database());
END
$$;
-- +goose StatementEnd
DROP TABLE leases;
DROP TABLE outbox;
DROP TABLE intents_projection;
DROP TABLE subject_keys;
DROP TABLE subjects;
DROP TABLE tenants;
DROP FUNCTION current_tenant();
