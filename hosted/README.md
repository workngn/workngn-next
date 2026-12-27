# Hosted workspace storage

This staging module exercises the [workspace policy](../internal/hosted/access.go) against PostgreSQL. The [staging HTTPS adapter](HTTP.md) runs only in an explicitly configured server. The local app still builds with the root Go module alone.

## Run locally or in CI

Use a disposable non-root Unix worker with Go 1.27 and a matching set of PostgreSQL server and client programs. Put the directory containing `initdb`, `pg_ctl`, `postgres`, `pg_dump` and `pg_restore` first on PATH. The suite has been run with PostgreSQL 17 and 19. For example, on a worker with PostgreSQL server tools installed and `pg_config` from the same version, run this from the repository root.

```sh
export PATH="$(pg_config --bindir):$PATH"
cd hosted
go mod download
go mod verify
go vet ./...
go test -race -count=1 -v ./...
```

Run these checks separately from the root module. Missing tools fail the test. No database service, URL, password or shared cluster is required. The tests initialize a new cluster in a private temporary directory, disable TCP, restrict the Unix socket to the current user and stop the cluster on cleanup. Use only a trusted single-user worker because the disposable fixture uses local trust authentication.

## Database roles and migration

Use a non-superuser migration owner for the staging database. The cluster administrator creates the following two separate group roles before migration. Both are non-login roles with no administrative powers.

- `workngn_identity` can issue a session after trusted verification. Its login has no ticket access.
- `workngn_runtime` can read and create tickets and update their body, subject to PostgreSQL row policies. It can resolve the current session, check membership, create a workspace for that session and revoke the session. It cannot list sessions, change membership directly, alter a ticket's workspace or issue sessions.

Neither login may own the schema, inherit the other role or bypass row security. The setup uses separate identity, runtime and migration pools. Tests also check direct SQL grants independently of the Go policy.

### Initialize or upgrade

For an empty database, `Migrate` applies all eight migrations in one transaction. It runs once during setup. Never call it at request time or against an existing schema.

1. [001](migrations/001_tickets.sql) creates the workspace and ticket tables.
2. [002](migrations/002_runtime.sql) separates runtime and identity access and invalidates legacy sessions.
3. [003](migrations/003_invitations.sql) adds invitations and membership changes.
4. [004](migrations/004_channels.sql) adds channels, messages and replies.
5. [005](migrations/005_invitation_preview.sql) lets the intended recipient preview an invitation.
6. [006](migrations/006_ticket_sources.sql) links tickets to messages and orders existing tickets.
7. [007](migrations/007_workspace_directory.sql) lists a signed-in user’s current workspaces.
8. [008](migrations/008_ticket_versions.sql) assigns a version to every ticket.

For an existing staging database, pause writes and take a protected backup. Check the full history in `hosted.schema_version` against the sequence above. Stop and investigate any gaps or unexpected versions. As the migration owner, apply only the remaining scripts once in numerical order, each in a transaction. Allow for locks and a table rewrite in 008. Verify the history and test access, ticket links and conflict handling before reopening writes with matching service and browser builds.

### Rollback limits

There are no reverse migrations. A failed transaction leaves earlier committed migrations in place. Preserve the current database and restore the matching pre-upgrade backup into a separate database. Use the matching older service and client in isolation. Changes made after the backup need separate reconciliation. Do not restore stale access grants. Follow the [recovery checks](#recovery-rehearsal-and-limits) below. Keep ticket edits disabled on any build that allows unconditional writes.

## Staging request flow

1. A trusted server calls `Issuer.SignIn` with evidence validated by its configured verifier. The verifier must check issuer, signature, audience, expiry and replay protection. Only the issuer and subject pair identifies a user. The test verifier recognizes invented identities only. No real verifier, browser callback or deployment is included.
2. The HTTPS handler sets the returned host-only, secure, HTTP-only, strict SameSite cookie. It returns the separate request value to same-origin code with caching disabled. Keep this value in memory. Never log either value or put them in URLs. The database stores a digest of the pair. Sessions last at most one hour.
3. Call `Gate.Resolve` on every same-origin HTTPS POST, including reads. Configure the exact trusted host and require the separate value in `X-Workngn-CSRF`. The resulting reference grants nothing on its own. Store methods bind it to one transaction, resolve current server records and hold row locks across the operation. The database enforces membership and ticket scope as well as the Go checks.
4. `CreateWorkspace` creates a new workspace and its initial owner together. Only the display name comes from the client. Equal names produce separate tenants. Ticket keys always include the workspace. Each edit requires the version the editor read. Only the first save for that version succeeds. Reconcile uncertain commits before retrying.
5. On sign-out, call `Store.SignOut` to invalidate the server session before clearing both browser values. If a reload loses the in-memory request value, return to verified sign-in and replace the cookie and request value together. A cookie alone cannot resume access. The abandoned pair expires at its original deadline. There is no recovery from local storage or an unverified client claim.

## Joining a workspace

Owners can invite an exact identity provider issuer and subject pair, including before first sign-in. A new invitation replaces the previous pending invitation for that identity in this workspace. The returned invitation ID locates the record. Acceptance requires a live session for the exact identity and the matching workspace. The invitation expires after seven days, can be revoked and works only once. The database assigns the invited role. An existing active member cannot use an invitation to change roles.

Invitations grant viewer or member access. An owner can promote a member separately, change a role or remove access. Membership changes serialize per workspace. The database checks the owner again after waiting for the workspace and refuses to remove or demote the last owner. Removing or demoting an owner revokes pending invitations they issued. A removed member needs a fresh invitation to rejoin.

The intended recipient can check the workspace name and offered role before joining. An expired, replaced, revoked or accepted invitation reveals neither field. The caller still needs a trusted way to identify recipients and deliver invitations privately. The adapter sends no messages and exposes no public directory.

## Channels and replies

Migration 004 adds workspace channels and one level of replies.

Every active workspace role can read the full channel history. Owners create channels. Members and owners can post or reply. There are no private channels or direct messages. The runtime role reads rows under membership policies. It has no direct write grant on either table. Restricted functions assign author IDs from the session and check membership before writes. Posts in one channel serialize through commit so a later page cannot skip an earlier pending post.

From this directory run `go test -race -count=1 -run 'TestTeamChannel|TestChannelDatabasePolicy' .` with the disposable fixture prerequisites above. These tests cover two independent sign-ins, cross-workspace and cross-channel rejection, direct database permissions, a role change while writing, 20 simultaneous replies and pagination. They restore channels and messages to a fresh database without restoring sessions, invitations or memberships. Access stays closed until a fresh sign-in and independent membership reconciliation. A removed member stays locked out.

## Tickets from conversations

[Migration 006](migrations/006_ticket_sources.sql) adds optional source references and a stable position to every ticket. Older tickets keep their text and IDs. They have no source and appear in ID order within each workspace. New tickets follow in insertion order. A database trigger serializes inserts per workspace through commit, including independent tickets. Editing text leaves the source and list position unchanged.

Only an owner or member can create a ticket from a message. The [request](HTTP.md#requests) names the workspace, channel and message together. Foreign keys enforce the same relationship on restore. Each message or reply can have one linked ticket. Teammates with read access can follow the ticket back to the original thread. No other channel text is copied into the ticket.

Run `go test -race -count=1 -run 'TestTicketFromMessage|TestUpgradeTicketSources|TestLinkedTicketAPI' .` to exercise concurrent creation, permissions, a staged upgrade from existing tickets, loopback HTTPS and backup recovery.

## Concurrent ticket edits

[Migration 008](migrations/008_ticket_versions.sql) adds an opaque version to existing and new tickets. Older clients that omit the version cannot save.

The store checks current membership and locks the ticket before checking its version. A conflict reveals no body, version or editor identity. Fetch the latest text through a separate authorized read. The [HTTPS protocol](HTTP.md#requests) describes how to compare and resubmit drafts. Backups preserve the version with the corresponding text. Reconcile current access and start fresh sessions before reopening restored data.

## Recovery rehearsal and limits

The tests restore a backup into a different database in the same disposable cluster, using the existing database roles. They exclude session, membership and invitation rows. A fresh sign-in alone grants no workspace access. The channel and linked-ticket tests then restore a single owner from a synthetic roster. Two issuers have assigned the same subject to different people. Only the exact issuer and subject pair from the roster receives access. Old sessions, a removed member and the other issuer’s user remain blocked.

For recovery, keep the restored database isolated. Reconcile the current issuer and subject for each membership against an independent trusted roster, verify ownership and require fresh sign-in. Check that revoked users cannot list, read or edit restored content. Issue fresh invitations only after confirming current permissions. If identities or grants are uncertain, keep the affected workspaces closed.

Keep deployment disabled. These tests do not rehearse restoring cluster roles on a clean host or verify a real membership source. A production service also needs sign-in integration, abuse controls, session lifecycle handling and independent recovery infrastructure. There is no billing, runner enrollment or publishing authority here.
