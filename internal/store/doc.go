// Copyright 2026 Bitwise Media Group Ltd.
// SPDX-License-Identifier: MIT

// Package store is ktiro's PostgreSQL runtime state: the connection contract, embedded goose migrations, row-level
// security and small repositories over the tables (docs/adr/0004, 0005 and 0006).
//
// # Connection contract
//
// ktiro reads one database reference, never a CloudNativePG type: [Config] is {host, port, name, sslmode, rootCA,
// auth}, where [Auth] is one of cert, password, gcp-iam or aws-iam. Each auth mode has a [Connector]; cert and password
// are implemented, and the IAM modes return [ErrNotImplemented] until the managed-database work. The in-cluster
// database takes client certificates only (docs/adr/0004): cert-manager issues and renews one per role.
//
// [ConfigFromEnv] reads the reference from seed variables. The application and the migrator are separate roles, read
// under [EnvPrefix] (KTIRO_DATABASE) and [MigratorEnvPrefix] (KTIRO_DATABASE_MIGRATOR) with the same suffixes:
//
//	<prefix>_HOST           required; the server host name
//	<prefix>_PORT           default 5432
//	<prefix>_NAME           required; the database name (ktiro)
//	<prefix>_SSLMODE        disable, allow, prefer, require, verify-ca or verify-full; default verify-full
//	<prefix>_ROOT_CA_FILE   optional; a PEM bundle path that verifies the server (the client certificate's ca.crt)
//	<prefix>_AUTH           password (default), cert, gcp-iam or aws-iam
//	<prefix>_USER           required; the role to log in as (ktiro_app, or ktiro_migrator)
//	<prefix>_CERT_FILE      cert auth: the PEM client certificate, whose common name is USER, re-read at every handshake
//	<prefix>_KEY_FILE       cert auth: its PEM private key
//	<prefix>_PASSWORD_FILE  password auth: a file holding the password, re-read for every new connection
//	<prefix>_PASSWORD       password auth: the password inline, for local development; exclusive with _PASSWORD_FILE
//
// The migrator inherits the connection variables (HOST through AUTH) from KTIRO_DATABASE_* unless it sets its own, so a
// deployment sets them once plus the migrator's own USER and credential. The credential variables (USER, CERT_FILE,
// KEY_FILE, PASSWORD_FILE, PASSWORD) are never inherited. The manifests set, with the CNPG provider:
//
//	KTIRO_DATABASE_HOST                ktiro-db-rw.ktiro.svc
//	KTIRO_DATABASE_PORT                5432
//	KTIRO_DATABASE_NAME                ktiro
//	KTIRO_DATABASE_SSLMODE             verify-full
//	KTIRO_DATABASE_ROOT_CA_FILE        /etc/ktiro/database/app/ca.crt
//	KTIRO_DATABASE_AUTH                cert
//	KTIRO_DATABASE_USER                ktiro_app
//	KTIRO_DATABASE_CERT_FILE           /etc/ktiro/database/app/tls.crt
//	KTIRO_DATABASE_KEY_FILE            /etc/ktiro/database/app/tls.key
//	KTIRO_DATABASE_MIGRATOR_USER       ktiro_migrator
//	KTIRO_DATABASE_MIGRATOR_CERT_FILE  /etc/ktiro/database/migrator/tls.crt
//	KTIRO_DATABASE_MIGRATOR_KEY_FILE   /etc/ktiro/database/migrator/tls.key
//
// # Roles
//
// The provisioner (CNPG managed roles and a Database resource now, terraform later) creates, without superuser,
// CREATEDB, CREATEROLE, BYPASSRLS or REPLICATION:
//
//   - ktiro_migrator, LOGIN, the owner of the ktiro database. [Migrate] connects as it, and it owns every schema
//     object the migrations create.
//   - ktiro_app, LOGIN, owning nothing. [Open] connects as it, and the migrations grant it schema usage, DML on the
//     tables and usage on the sequences.
//
// The migrations revoke CONNECT on the database from PUBLIC and grant it to ktiro_app, so no other LOGIN role on the
// server can open a session in it; the migrator connects as the owner.
//
// [Open] refuses a role that is a superuser or has BYPASSRLS, because either would see every tenant's rows.
//
// # Tenancy
//
// Every table except tenants carries tenant_id, with ENABLE and FORCE ROW LEVEL SECURITY and a policy comparing it to
// the transaction-local ktiro.tenant setting. [DB.WithTenant] sets it for one transaction; a query without it sees no
// rows. Every tenant-scoped repository method goes through WithTenant.
//
// Ciphertexts are opaque bytes here: encryption lives in internal/crypto, which this package does not import.
package store
