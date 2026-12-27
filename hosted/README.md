# Hosted workspace storage

This staging module exercises the [workspace policy](../internal/hosted/access.go) against PostgreSQL. The [staging HTTPS adapter](HTTP.md) runs only in an explicitly configured server. The local app still builds with the root Go module alone.

For a private staging service with operator-managed TLS, a preconfigured database and OpenID Connect, see [the service runbook](service/README.md).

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
- `workngn_runtime` can read and create tickets and update their body, priority, status and assignment, subject to PostgreSQL row policies. It can resolve the current session, check membership, create a workspace for that session and revoke the session. It cannot list sessions, change membership directly, alter a ticket's workspace or issue sessions.

Neither login may own the schema, inherit the other role or bypass row security. The setup uses separate identity, runtime and migration pools. Tests also check direct SQL grants independently of the Go policy.

### Initialize or upgrade

For an empty database, `Migrate` applies all eighteen migrations in one transaction. It runs once during setup. Never call it at request time or against an existing schema.

1. [001](migrations/001_tickets.sql) creates the workspace and ticket tables.
2. [002](migrations/002_runtime.sql) separates runtime and identity access and invalidates legacy sessions.
3. [003](migrations/003_invitations.sql) adds invitations and membership changes.
4. [004](migrations/004_channels.sql) adds channels, messages and replies.
5. [005](migrations/005_invitation_preview.sql) lets the intended recipient preview an invitation.
6. [006](migrations/006_ticket_sources.sql) links tickets to messages and orders existing tickets.
7. [007](migrations/007_workspace_directory.sql) lists a signed-in user’s current workspaces.
8. [008](migrations/008_ticket_versions.sql) assigns a version to every ticket.
9. [009](migrations/009_workspace_usage.sql) adds an owner usage summary and optional staging seat limits.
10. [010](migrations/010_ticket_activity.sql) adds triage fields, workspace-specific assignment references and ticket activity. Existing tickets start unassigned with normal priority in the backlog. No earlier history is inferred.
11. [011](migrations/011_member_names.sql) adds voluntary names and replaces existing message author IDs with workspace-specific references.
12. [012](migrations/012_contributions.sql) adds an author index and a lookup restricted to the current member. Allow time for indexing message history before reopening writes.
13. [013](migrations/013_invite_requests.sql) adds temporary workspace-specific invitation requests. Exclude `hosted.invite_requests` data from recovery exports along with sessions, memberships and invitations.
14. [014](migrations/014_direct.sql) assigns each membership a private messaging period and adds participant-only conversations. Allow for a membership table rewrite.
15. [015](migrations/015_ticket_checklists.sql) adds immutable saved checklist history per ticket version. Apply before deploying matching ticket readers and runner controls. The migration creates no entries for existing tickets.
16. [016](migrations/016_account_closure.sql) records irreversible account closure and prevents new sessions and active memberships for closed identities. Apply before enabling [account closure](HTTP.md#close-your-team-account).
17. [017](migrations/017_ownership.sql) adds [ownership transfers](BROWSER.md#transfer-workspace-ownership) with separate sender and recipient reviews. Exclude `hosted.ownership_offers` data during recovery. Restore current roles only from verified independent records.
18. [018](migrations/018_mentions.sql) adds [channel mentions](BROWSER.md#mention-a-teammate) to posts and replies. Existing messages start with no mentions.
19. [019](migrations/019_reactions.sql) adds [channel reactions](BROWSER.md#react-to-a-post-or-reply). Keep the reaction rows with messages and workspace member references during recovery. They grant no access. The client, service guard and local stage require schema 19.

**Checklist privacy.** Saving keeps a checklist derived from ticket text even after the text is edited. All current and future ticket readers can see earlier saved versions. The record includes a timestamp and the saver’s workspace-local member reference. The server resolves the current display name when available. Display names are self-chosen. No runner identity, machine path, grant or session is part of the record. Protect these entries as ticket content in backups. Reconcile memberships independently before restoring access. A saved checklist cannot restore an account or reconnect a runner.

For an existing staging database, pause writes and take a protected backup. Check the full history in `hosted.schema_version` against the sequence above. Stop and investigate any gaps or unexpected versions. As the migration owner, apply only the remaining scripts once in numerical order, each in a transaction. Allow for locks, ticket rewrites in 008 and message updates in 011. Verify old message and linked ticket authors against the new directory. Verify the history and test access, ticket links and conflict handling before reopening writes with matching service and browser builds.

### Rollback limits

There are no reverse migrations. A failed transaction leaves earlier committed migrations in place. Preserve the current database and restore the matching pre-upgrade backup into a separate database. Use the matching older service and client in isolation. Changes made after the backup need separate reconciliation. Do not restore stale access grants. Follow the [recovery checks](#recovery-rehearsal-and-limits) below. Keep ticket edits disabled on any build that allows unconditional writes.

## Staging request flow

1. The trusted server’s issuer uses its configured verifier to validate sign-in evidence. The verifier must check issuer, signature, audience, expiry and replay protection. Only the issuer and subject pair identifies a user. The test verifier recognizes invented identities only. For the staging callback see [OpenID Connect](OIDC.md).
2. The HTTPS handler sets separate host-only, Secure, HTTP-only, strict SameSite session and recovery cookies. It returns the separate request value to same-origin code with caching disabled. Keep this value in memory. Never log these values or put them in URLs. The database stores only a digest of the session cookie and request value. Sessions last at most one hour.
3. Use `Gate.Resolve` on ordinary same-origin HTTPS requests, including reads and sign-out. Configure the exact trusted host and require the separate value in `X-Workngn-CSRF`. The resulting reference grants nothing on its own. Store methods bind it to one transaction, resolve current server records and hold row locks across the operation. The database enforces membership and ticket scope as well as the Go checks.
4. `CreateWorkspace` creates a new workspace and its initial owner together. Only the display name comes from the client. Equal names produce separate tenants. Ticket keys always include the workspace. Each edit requires the version the editor read. Only the first save for that version succeeds. Reconcile uncertain commits before retrying.
5. On reload use the [browser session protocol](HTTP.md#browser-session) to verify both cookies against the existing session before asking for the current workspace list. Never extend the lifetime on resume. A session created before recovery was enabled or via the single-cookie `Issuer.SignIn` helper needs a new sign-in after reload.
6. On sign-out call `Store.SignOut` to revoke the session before expiring both browser cookies. A failed sign-out may leave the session usable until its original deadline.

## Joining a workspace

The [invitation request flow](BROWSER.md#request-an-invitation) lets an owner invite a signed-in person without exchanging sign-in subjects. The server stores a digest of the random code, its confirmation reference, workspace scope, expiry and private session and user references. A request lasts at most 15 minutes. One row per account is replaced on the next request, including expired rows. The runtime cannot list or edit this table directly. Keep request data out of diagnostics, backups and restored grants.

Owners can invite an exact identity provider issuer and subject pair, including before first sign-in. A new invitation replaces the previous pending invitation for that identity in this workspace. The returned invitation ID locates the record. Acceptance requires a live session for the exact identity and the matching workspace. The invitation expires after seven days, can be revoked and works only once. The database assigns the invited role. An existing active member cannot use an invitation to change roles.

Invitations grant viewer or member access. An owner can promote a member separately, change a role or remove access. Membership changes serialize per workspace. The database checks the owner again after waiting for the workspace and refuses to remove or demote the last owner. Removing or demoting an owner revokes pending invitations they issued. A removed member needs a fresh invitation to rejoin.

The intended recipient can check the workspace name and offered role before joining. An expired, replaced, revoked or accepted invitation reveals neither field. The caller still needs a trusted way to identify recipients and deliver invitations privately. The adapter sends no messages and exposes no public directory.

## Channels and replies

Migration 004 adds workspace channels and one level of replies.

Every active workspace role can read the full channel history. Owners create channels. Members and owners can post or reply. All channels are shared. Direct messages use separate storage and access checks. The runtime role reads rows under membership policies. It has no direct write grant on either table. Restricted functions assign author IDs from the session and check membership before writes. Posts in one channel serialize through commit so a later page cannot skip an earlier pending post.

From this directory run `go test -race -count=1 -run 'TestTeamChannel|TestChannelDatabasePolicy' .` with the disposable fixture prerequisites above. These tests cover two independent sign-ins, cross-workspace and cross-channel rejection, direct database permissions, a role change while writing, 20 simultaneous replies and pagination. They restore channels and messages to a fresh database without restoring sessions, invitations or memberships. Access stays closed until a fresh sign-in and independent membership reconciliation. A removed member stays locked out.

## Tickets from conversations

[Migration 006](migrations/006_ticket_sources.sql) adds optional source references and a stable position to every ticket. Older tickets keep their text and IDs. They have no source and appear in ID order within each workspace. New tickets follow in insertion order. A database trigger serializes inserts per workspace through commit, including independent tickets. Editing text leaves the source and list position unchanged.

Only an owner or member can create a ticket from a message. The [request](HTTP.md#requests) names the workspace, channel and message together. Foreign keys enforce the same relationship on restore. Each message or reply can have one linked ticket. Teammates with read access can follow the ticket back to the original thread. No other channel text is copied into the ticket.

Run `go test -race -count=1 -run 'TestTicketFromMessage|TestUpgradeTicketSources|TestLinkedTicketAPI' .` to exercise concurrent creation, permissions, a staged upgrade from existing tickets, loopback HTTPS and backup recovery.

## Personal contribution export

The [staging export](HTTP.md#export-your-contributions) includes the signed-in member’s display name and messages for one authorized workspace. Ticket text is collaborative and lacks reliable authorship. Neither assignment nor a source link identifies a ticket’s writer, so ticket data stays out of this export. This endpoint covers only the contributions listed here. Download any contributions you need before closing your account. This export does not provide complete account portability.

Run `go test -race -count=1 -run 'TestExport|TestUpgradeTicketSources|TestIndependentClusterRecovery' .` inside this module to check paging, authorization, concurrent revocation, migration and restore.

## Workspace names

[Display names](HTTP.md#names-in-a-workspace) are optional and local to each workspace. They are visible to active members and stored alongside workspace references. They carry no proof of identity. Removing someone hides their directory entry while retaining their name in protected storage. The same identity can recover its previous name if admitted again. Treat these names as sensitive during backup and recovery. Discard client caches of author IDs before reopening an upgraded workspace.

## Private conversations

The [direct message API](HTTP.md#direct-messages) uses two dedicated tables. Neither database login has direct read or write privileges on them. Restricted functions check the session, both participants, the workspace and both active membership periods. There is no owner override. Direct messages are excluded from channel, ticket, usage, agent and account export paths.

Each removal ends a membership period. Both people lose access to that conversation, even after a later invitation. Role changes alone preserve the period. A viewer can still read their conversations but neither participant can send while either person is a viewer.

Messages remain in the database and protected backups after removal. No automatic erasure schedule or end-to-end encryption is provided. Operators with database or backup access can read the content. Keep backups private and keep the service in staging.

Restore content without any membership grants. Fresh grants receive new `direct_period` values, which leave old conversations inaccessible. Only reuse a period when an independent current roster proves uninterrupted membership for that exact workspace and verified identity. Check both participants independently. Never infer current authorization from backed-up message rows, pair references or old grants. If continuity is uncertain, issue a fresh period and leave the earlier history sealed.

Run `go test -race -count=1 -run 'TestDirectPrivacyAPI|TestDirectConcurrencyAndRoles|TestIndependentClusterRecovery' .` in this module to exercise participant isolation, concurrent creation, removal, viewer restrictions and independent-cluster recovery.

## Ticket triage and history

Assignment choices use a workspace-specific reference that carries no authority. Treat the private reference table as sensitive backup data. Keep it and the activity records in recovery exports while excluding access grants. Reconcile current membership separately. A removed assignee’s reference survives on the ticket and in its history. Only active owners and members are eligible for new assignments.

PostgreSQL records each creation and each change to assignment, priority or status in the same transaction as the ticket. The runtime cannot rewrite activity. The [protocol](HTTP.md#ticket-assignments-and-activity) covers paging and version conflicts.

## Concurrent ticket edits

[Migration 008](migrations/008_ticket_versions.sql) adds an opaque version to existing and new tickets. Older clients that omit the version cannot save.

The store checks current membership and locks the ticket before checking its version. A conflict reveals no body, version or editor identity. Fetch the latest text through a separate authorized read. The [HTTPS protocol](HTTP.md#requests) describes how to compare and resubmit drafts. Backups preserve the version with the corresponding text. Reconcile current access and start fresh sessions before reopening restored data.

## Workspace usage and seats

Current owners can read the [usage summary](HTTP.md#requests). It counts active owners, members and viewers as one seat each. Pending invitations reserve no seats. The channel, top-level message, reply and ticket counts describe stored records. These counts exclude model usage and provider charges. There is no checkout or billing integration.

Migration 009 leaves plan and limit unset. For an isolated staging fixture, the migration owner can set both fields with a parameterized update. Bind the workspace ID, an illustrative label and a positive integer. The runtime cannot set these fields.

```sql
UPDATE hosted.workspaces SET plan_name = $2, seat_limit = $3 WHERE id = $1;
```

Acceptance checks the cap while holding the same workspace lock as membership and plan changes. Reducing a limit keeps current access and blocks joins until a seat is available. A refused invitation can be reviewed and accepted again while it is still pending and unexpired. The recipient receives the usual denial without plan details.

### Synthetic subscription lifecycle

Run `go test -race -count=1 -run '^TestSubscription' .` with the PostgreSQL prerequisites above. Operators can opt into the [isolated staging exercise](service/SIMULATION.md). The [sandbox ledger](service/subscriptions.sql) is separate from normal migrations. Only the migration owner can apply simulated events. Both service logins lack direct ledger access. Current workspace owners can view the latest simulated status and up to five test invoices via **People → View usage**. No application route accepts events. Never install this module on a shared database.

The fixture models one event stream per workspace. Test event IDs and invoice IDs are globally unique across workspaces. Consecutive steps start at one. Exact retries return `duplicate` even after later changes. A different payload under the same ID, a gap, a stale step or a conflicting invoice returns `rejected` without consuming the step. Retry gaps after the missing events arrive. The invoice view shows the last payment state for each bill. The ledger retains previous deliveries. Seat updates and events commit together under the same workspace lock used by invitation acceptance.

| Test event | Invoice and plan | Effect on future joins |
| --- | --- | --- |
| `paid` | New invoice for `Test 3` or `Test 8`, or the exact failed invoice and tier | Allow up to three or eight seats |
| `failed` | New renewal invoice after a payment | Reduce the limit to one |
| `refunded` | Full refund of the latest paid invoice | Reduce the limit to one |
| `cancelled` | No invoice or plan, immediately following a payment or failed renewal | Reduce the limit to one without changing invoice history |

All outcomes retain current roles, access and content. A fresh payment can restart a cancelled or refunded plan. The recovery test restores a synthetic archive to an independent cluster, replays the paid event, applies a later cancellation and checks the cap with a fresh session and separately reconciled owner.

These fixture rules are illustrative. They do not set prices, terms, billing periods or a retention policy. They model no currency amounts, partial refunds, provider fees or AI usage. Live checkout would need a selected provider, authenticated event delivery, an authoritative subscription-to-workspace mapping, post-restore reconciliation and review of pricing and terms.

### Restoring seat limits

After recovery, compare restored limits with current operator configuration before accepting invitations. Usage is recalculated from restored content and reconciled memberships. Keep joins paused when reverting to a schema without the seat check. Run `go test -race -count=1 -run 'Usage|IndependentClusterRecovery' .` for the isolated admission and recovery tests.

## Recovery rehearsal and limits

On a trusted disposable worker, follow the [PostgreSQL prerequisites](#run-locally-or-in-ci) and run this from the repository root. Use matching PostgreSQL binaries for both clusters. No database connection details or real identities are needed.

```sh
cd hosted
go test -race -count=1 -v -run '^TestIndependentClusterRecovery$' .
```

1. The test creates a private, socket-only PostgreSQL cluster. It backs up a channel, message, reply and linked ticket with `pg_dump`, excluding session, membership, invitation and invitation request rows. It then removes one member, demotes another to viewer and revokes a pending invitation.
2. The test shuts down and removes the source cluster. It initializes a second cluster with a different system identifier and fresh database roles, then uses `pg_restore` in a single transaction. The archive includes the schema, so this step skips `Migrate`.
3. It checks role restrictions and verifies that old sessions fail and new sign-ins have no workspace access. An unresolved identity or a missing owner must roll back the whole roster import.
4. The test applies a separate synthetic roster by exact issuer and subject. It verifies that the owner can edit, the viewer can only read, and the removed member and a second issuer’s user with the same subject stay locked out. The old invitation must fail. It compares the restored conversation, ticket version and source link with the originals and rejects a stale edit.

Record the PostgreSQL version and the timing lines printed by the test. Backup is measured separately. Total recovery runs from destination initialization through role setup, restore, access checks, reconciliation and final verification. A failure blocks reopening. Preserve the original backup, investigate and repeat in a fresh isolated environment.

When using the optional simulation, follow its [additional recovery rules](service/SIMULATION.md#stop-and-recover). Keep deployment disabled. The rehearsal uses a tiny dataset on one machine and recreates roles from a fixture. Its timings do not establish recovery objectives. It does not test a clean host, encrypted off-site backup retrieval, point-in-time recovery, cross-version upgrades or a real identity provider. In a real recovery, keep restored workspaces isolated until a trusted, current membership source confirms each identity, role and owner. Preserve closed accounts and apply subsequent closures from independent records before granting access. Require fresh sign-in, check revoked access and issue new invitations only after reconciliation.
