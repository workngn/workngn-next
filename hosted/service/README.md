# Serve a private team stage on one Mac

`workngn-team` binds IPv4 loopback only. It requires an existing private
PostgreSQL database, an operator-managed HTTPS certificate and a trusted
[OpenID Connect issuer](../OIDC.md). It never creates a database, migrates
a schema, creates accounts on behalf of the operator or starts a provider.
Use synthetic staging data only. Never expose the listener publicly or
point it at a production database. For an offline exercise without an
issuer, use [workngn-stage](../LOCAL.md) instead.

## Rehearse without credentials

From `hosted`, use Go 1.27, the project's Playwright dependencies and
PostgreSQL 19 tools on PATH. This builds the binary, uses disposable TLS
and SCRAM credentials and runs Chromium and WebKit against a test issuer.
Neither provider configuration nor a database connection string is needed.

```sh
go mod verify
go test -race -count=1 -tags teamsmoke -run '^TestOIDCServiceBrowser$' -v .
```

## Prepare an empty staging database

Keep the service stopped. Have the database operator provide a dedicated
database, restricted Unix socket and separate migration login. Review
[database roles](../README.md#database-roles-and-migration). Example
provisioning for a **new isolated cluster only** follows.

```sql
CREATE ROLE migrator LOGIN;
CREATE ROLE workngn_runtime NOLOGIN;
CREATE ROLE workngn_identity NOLOGIN;
CREATE ROLE app LOGIN IN ROLE workngn_runtime;
CREATE ROLE auth LOGIN IN ROLE workngn_identity;
CREATE DATABASE staging OWNER migrator;
```

Use private operator tooling to provision different SCRAM-SHA-256
passwords for `app` and `auth`. Do not put secrets in SQL history, shell
arguments, URLs, environment variables or the repository. Require
`local staging app,auth scram-sha-256` ahead of any matching local rules
in `pg_hba.conf`. Reload the PostgreSQL configuration. Restrict the
socket directory to the database operator and service group (0750 or
0700). Use a dedicated group if needed. Prevent TCP access. Keep the
migration login and its credentials out of the service account.

From `hosted`, point `psql` at the verified private socket. Confirm
`current_database()`, `current_user` and the cluster identifier against
independent operator records. The migration owner must be able to read
`pg_catalog.pg_control_system()`. If restricted, have the administrator
grant that function to the migration owner in this database.

```sh
socket=/private/var/run/workngn-pg
psql -X -h "$socket" -U migrator -d staging -c \
  'SELECT current_database(), current_user, system_identifier FROM pg_control_system()'
```

For a new database only, inspect migrations 001–019 and run them in
order as one transaction. If your installation already applied them,
skip this step. Stop on any error.

```sh
set --
for migration in migrations/0[01][0-9]_*.sql; do
  set -- "$@" -f "$migration"
done
test "$#" = 38 && psql -X -h "$socket" -U migrator -d staging \
  -v ON_ERROR_STOP=1 --single-transaction "$@"
```

## Check and install the service guard

Review [guard.sql](guard.sql) before applying it. The guard has a fixed
search path, runs as the non-administrative migration owner and returns
only a readiness decision. It checks the approved database and cluster,
write availability, role separation, row security, issuer and presence
of active owners. Never transfer ownership to a service login.

```sh
psql -X -h "$socket" -U migrator -d staging -v ON_ERROR_STOP=1 \
  -c 'SELECT array_agg(version ORDER BY version) FROM hosted.schema_version'
```

Require exactly 1 through 19. Install the guard once, without any prior
approval record. The server cannot open until the operator approves.

```sh
psql -X -h "$socket" -U migrator -d staging -v ON_ERROR_STOP=1 -f service/guard.sql
```

For an existing schema 15, 16, 17 or 18 service, stop it and disable approval before
the upgrade. Take a verified backup. As migration owner, apply only the
missing migrations through `019_reactions.sql` in order. In that transaction
add `simulate boolean NOT NULL DEFAULT false` if missing from the approval
table. Keep the existing `simulation_ok` function if already installed.
Install any missing guard functions including `ready_v19` with their REVOKE
and GRANT statements. Keep the existing guard schema and approval table.
The previous guard function refuses schema 19 and this build requires
the new function. Verify all four account and transfer triggers are enabled and repeat the role,
cluster and recovery checks before approving startup. Never roll back
to an earlier snapshot without reconciling subsequent account closures.

The [optional simulation](SIMULATION.md) uses a separate, isolated
exercise with explicit operator approval. Leave `simulate` false for
ordinary staging. Never install the module on a shared service.

## Configure the service

Create an owner-only directory (0700) for the non-root service user.
Supply the following regular files (0600), outside the checkout. Never
use shared or synced storage, symlinks or hard links. Give the HTTPS
host its own DNS name resolving to `127.0.0.1` and reserve every port
of that hostname for this application. Choose an explicit port above
1023. The example uses reserved placeholder names. Substitute the
reviewed configuration before use.

- `server.pem` contains the server certificate chain matching the hostname.
  `server-key.pem` holds its private key. Use an operator-trusted certificate.
- `issuer-key.pem` contains the pinned RS256 signing public key in
  SubjectPublicKeyInfo PEM format. With `"roots":"private"`, supply
  `issuer-ca.pem` for token endpoint TLS. Use `"roots":"system"` to use
  system trust instead. This never disables hostname verification.
- `runtime.pass` and `identity.pass` hold the corresponding database
  passwords, one per file with an optional final newline.
- `team.json` contains exactly the following fields as strings.

```json
{
  "host": "team.example.invalid:8443",
  "socket": "/private/var/run/workngn-pg",
  "port": "5432",
  "database": "staging",
  "runtime": "app",
  "identity": "auth",
  "issuer": "https://accounts.example.invalid",
  "authorize": "https://accounts.example.invalid/authorize",
  "token": "https://accounts.example.invalid/token",
  "client": "team-staging",
  "roots": "private"
}
```

The provider must support a public client using code flow with S256
PKCE and an exact redirect to `https://team.example.invalid:8443/auth/callback`.
Sign-in redirects the user to that provider and exchanges the code
server-side. Never log callback URLs, cookies or request bodies.

## Approve and start

Recheck the cluster identifier, host, issuer, client, login roles,
signing key, current grants and workspace owners. **After recovery,
complete the independent reconciliation below before approving.**
As the migration owner in the verified staging database, substitute the
exact values from your reviewed settings. This operation inserts a
single binding. If one exists, stop and review it.

```sql
INSERT INTO workngn_service.approval
  (cluster_id,database_id,host,issuer,client_id,runtime_login,identity_login,enabled)
SELECT system_identifier,(SELECT oid FROM pg_database WHERE datname=current_database()),
       'team.example.invalid:8443','https://accounts.example.invalid','team-staging',
       'app','auth',true
FROM pg_control_system();
```

Build from `hosted`, then run as the service user. Use the physical
absolute path of the private configuration directory.

```sh
go build -o workngn-team ./cmd/workngn-team
./workngn-team -config /absolute/private/directory
```

Open `https://team.example.invalid:8443/team/` after startup. A normal
HTTPS GET to `/readyz` on the same host returns 204 when ready and 503
when unavailable. No account, key or connection details are returned.
The listener requires TLS 1.3 with matching SNI and Host. Do not bypass
browser trust checks.

## Maintenance and recovery

Pause by running `UPDATE workngn_service.approval SET enabled=false`
as the migration owner. New requests fail readiness. Send SIGTERM and
wait for exit before changing storage. The service allows up to 15
seconds to drain. Check any interrupted writes before retrying. A clean
restart preserves valid hosted sessions. After maintenance on the same
verified cluster, review the existing binding before re-enabling it.

Use the [independent recovery procedure](../README.md) on a new cluster.
Restrict ordinary logical dumps to the `hosted` schema. If the optional
simulation is active, include `sandbox` in the same dump and follow its
[additional recovery checks](SIMULATION.md#stop-and-recover). **Exclude**
`hosted.sessions`, `hosted.memberships`, `hosted.invitations`, `hosted.ownership_offers` and
`hosted.invite_requests` table data. Never restore the service guard or
approval. Keep the service stopped throughout recovery.

1. Restore the hosted schema and data into an empty database with fresh
   restricted roles. Do not reapply migrations over a restored schema.
2. Verify schema versions, issuer and identity mappings. Keep every
   closed identity and its closure timestamp. Before sign-in is possible,
   reconcile any later closures from independent operator records, including
   identities first seen after the backup. Preserve the exact issuer and
   subject binding and keep the user closed even without any memberships.
   If closure records are incomplete, keep approval disabled. Reconcile
   current access from independent operator records for every workspace.
   Confirm an active owner in each. Keep removed accounts excluded and
   use fresh membership periods to keep historical direct messages sealed.
   Verify previous sessions cannot resume and check seat limits.
3. Reinstall the guard, verify the new cluster identifier and database,
   then explicitly approve and start. A physical clone can retain the
   original cluster identity. Do not use a physical clone in this flow.

These checks supplement operator review. They cannot establish whether
a historical membership is legitimate. The test provider is never part
of the binary. Multi-host access, external provider verification, abuse
controls and production operations remain outside this rehearsal.
