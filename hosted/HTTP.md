# Shared workspace HTTPS protocol

This adapter is for isolated staging tests. It starts no listener. The [local app](../README.md) does not use this service.

The optional [OpenID Connect handler](OIDC.md) replaces the proof exchange
at `/api/sign-in` with separate `/auth/` routes. Session resume, sign-out
and authorized workspace requests use the same API below.

## Trusted boundary

Configure `hosteddb.API` with all three fields before serving requests.

- `Gate.Host` is the trusted host with any non-default port. Set it from configuration. Never infer it from request or forwarding headers.
- `Issuer` has a separate identity database pool and a trusted server-side verifier. The verifier consumes sign-in evidence and checks the issuer, audience, signature, expiry and replay protection. Only the verified issuer and subject identify the actor.
- `Store` uses the restricted runtime pool described in [database setup](README.md#database-roles-and-migration). Neither pool may own the schema or bypass row policies.

Serve the handler over direct HTTPS on a dedicated origin. All requests use POST, including reads. Require the exact HTTPS Origin and accept only same-origin fetches when the browser provides fetch metadata. Send a single UTF-8 JSON object with `Content-Type: application/json`. Every field in the table is required and has a string value. Extra fields, duplicates, query strings and bodies over 256 KiB are rejected. All responses are JSON with caching disabled.

## Browser session

Exchange the trusted sign-in proof once. The HTTPS handler sets two host-only, Secure, HTTP-only, strict SameSite cookies on the root path. `__Host-workngn` identifies the session and `__Host-workngn-recovery` holds an independent random recovery value. Each expires within an hour. Keep the separate returned `csrf` value in page memory and send it in `X-Workngn-CSRF` on ordinary reads and writes, including sign-out. Never put sign-in evidence, cookies or request values in URLs, web storage, diagnostics or logs.

On reload, POST an empty JSON object to `/api/session/resume` with exactly one `X-Workngn-Resume: 1` header and no CSRF header. The same HTTPS, origin and JSON rules apply. Both cookies must match a single active session. The server derives the request value from the recovery cookie using SHA-256 with a fixed context prefix and verifies the digest of the session cookie and request value against the live session. A successful response returns only the original `csrf` value. It calls no identity provider, sets no cookies and never extends the expiry. Read `/api/workspaces/list` with the recovered value to check current access.

Treat the cookie pair as sensitive as a signed-in session. Trusted same-origin scripts can request the in-memory proof. Keep untrusted content and services off the entire host because cookies are shared across ports. Neither cookie alone can resume the session. Older sessions without the recovery cookie require a fresh sign-in after reload. No database migration is needed.

Sign-out revokes the session before expiring both cookies. Clearing browser data alone does not revoke a server session. After a session change discard drafts, pending responses and the in-memory request value. Other tabs may request a fresh session check but must never receive credentials from another tab. On failure, keep workspace content hidden. A transient outage permits a manual retry of the check only. Never replay an interrupted write.

## Requests

Success returns HTTP 200. A dash in the response column means an empty object.

| Path | Request fields | Response fields |
| --- | --- | --- |
| `/api/sign-in` | `proof` | `csrf` |
| `/api/session/resume` | Empty object | `csrf` |
| `/api/sign-out` | Empty object | — |
| `/api/account/export` | `workspaceID`, `afterChannelID`, `afterMessageID`, `limit` | `name`, `messages` |
| `/api/workspaces/usage` | `workspaceID` | `plan`, `seatLimit`, `activeSeats`, `channels`, `messages`, `replies`, `tickets`, optional `simulation` |
| `/api/workspaces/usage` | `workspaceID`, `scope` set to `seats` | `seatAvailable` |
| `/api/workspaces/list` | Empty object | `workspaces` |
| `/api/workspaces/create` | `name` | `workspaceID` |
| `/api/invite-requests/create` | `workspaceID` | `code`, `confirmation`, `expiresAt` |
| `/api/invite-requests/read` | `workspaceID`, `code` | `confirmation`, `expiresAt` |
| `/api/invite-requests/revoke` | `workspaceID`, `code` | — |
| `/api/invite-requests/confirm` | `workspaceID`, `code`, `confirmation`, `role` | `inviteID` |
| `/api/invites/create` | `workspaceID`, `recipientIssuer`, `recipientID`, `role` | `inviteID` |
| `/api/invites/read` | `workspaceID`, `inviteID` | `name`, `role` |
| `/api/invites/revoke` | `workspaceID`, `inviteID` | — |
| `/api/invites/accept` | `workspaceID`, `inviteID` | — |
| `/api/members/remove` | `workspaceID`, `recipientIssuer`, `recipientID` | — |
| `/api/direct/open` | `workspaceID`, `memberID` | `id`, `memberID` |
| `/api/direct/list` | `workspaceID`, `after`, `limit` | `conversations` |
| `/api/direct/messages` | `workspaceID`, `conversationID`, `after`, `limit` | `messages` |
| `/api/direct/send` | `workspaceID`, `conversationID`, `body` | `id`, `authorID`, `body`, `createdAt` |
| `/api/channels/create` | `workspaceID`, `name` | `channel` |
| `/api/channels/list` | `workspaceID`, `after`, `limit` | `channels` |
| `/api/messages/create` | `workspaceID`, `channelID`, `parentID`, `body` | `message` |
| `/api/messages/create` | `workspaceID`, `channelID`, `parentID`, `body`, `mentionIDs` | `message` |
| `/api/reactions/set` | `workspaceID`, `channelID`, `messageID`, `reaction`, `active` | empty object |
| `/api/reactions/list` | `workspaceID`, `channelID`, `after`, `limit` | `reactions` |
| `/api/messages/list` | `workspaceID`, `channelID`, `after`, `limit` | `messages` |
| `/api/messages/list` | `workspaceID`, `scope` set to `mentions`, `after`, `limit` | `messages` mentioning the signed-in member |
| `/api/tickets/from-message` | `workspaceID`, `channelID`, `messageID`, `body` | `ticket` |
| `/api/tickets/list` | `workspaceID`, `after`, `limit` | `tickets` |
| `/api/tickets/list` | `workspaceID`, `channelID`, `after`, `limit` | `tickets` with channel link summaries |
| `/api/tickets/source` | `workspaceID`, `ticketID` | `channel`, `message`, `root` |
| `/api/members/directory` | `workspaceID`, `after`, `limit` | `members` |
| `/api/members/name` | `workspaceID`, `name`, `expectedName` | `id`, `name`, `role`, `self` |
| `/api/members/list` | `workspaceID`, `after`, `limit` | `members` |
| `/api/tickets/activity` | `workspaceID`, `ticketID`, `after`, `limit` | `version`, `status`, `priority`, `assigneeID`, `events` |
| `/api/tickets/triage` | `workspaceID`, `ticketID`, `version`, `status`, `priority`, `assigneeID` | `body`, `version`, `status`, `priority`, `assigneeID` |
| `/api/tickets/create` | `workspaceID`, `ticketID`, `body` | — |
| `/api/tickets/read` | `workspaceID`, `ticketID` | `body`, `version`, `status`, `priority`, `assigneeID` |
| `/api/tickets/edit` | `workspaceID`, `ticketID`, `body`, `version` | `body`, `version`, `status`, `priority`, `assigneeID` |

The workspace list contains only active memberships for the signed-in person. Each entry has `id`, `name` and the current `role` (`owner`, `member` or `viewer`). Entries sort by UTF-8 name and then ID. An empty array means no active memberships. Pending invitations stay separate. Use the ID for selection because names can repeat. Render names as untrusted text. Refresh after joining or changing access and clear stale selections on loss of access. The directory does not grant access to any operation.

Only current owners can read workspace usage. Counts are numbers. Messages exclude replies. A workspace without an explicitly configured staging plan returns an empty plan string and a null seat limit. A full workspace denies invitation acceptance with HTTP 403 and leaves the pending invitation available for a later retry. No plan details are sent to invitees.

For an invitation screen, owners can request `scope` set to `seats`. The response contains only the boolean `seatAvailable`. It is true when the workspace has no limit or the active count is below the limit. This check reserves no seat and does not confirm an invitation. Acceptance checks access and capacity again.

An [opted-in staging exercise](service/SIMULATION.md) returns `simulation` only after a synthetic event for the requested workspace. Its `status` is `paid`, `failed`, `refunded` or `cancelled`. The `invoices` array contains up to five synthetic records ordered by latest update. Each has an invented `id`, `plan` and `status`. Cancellation does not rewrite past invoices. No event keys, amounts, external identifiers or model usage are included. No API accepts simulation events.

Invitation roles are `member` and `viewer`. The recipient fields identify the intended invitee or member. An invitation ID alone grants no access. Only the intended identity can preview or accept it while it remains active. Show the returned name and role before confirmation. Accept with the same workspace and invitation IDs. Acceptance rechecks the grant. An unsuccessful preview or a changed selection must clear the prior confirmation. Ticket IDs are scoped to their workspace. Bodies accept 1 to 32,768 UTF-8 bytes.

Owners create channels with unique names of 1 to 60 characters without surrounding whitespace. Channel objects include `id` and `name`. Members and owners can post plain text of 1 to 16,000 characters. Use an empty `parentID` for a new message or a top-level message ID from this channel for a reply. Message objects include `id`, `parentID`, `authorID`, `body` and `createdAt`. Render names and messages as untrusted text.

For shared posts and replies, `mentionIDs` is a comma-separated string of up to ten distinct workspace member references selected from the directory. Omit it for ordinary posts. Each recipient must be active, in this workspace and different from the sender. The server checks recipients and saves the post together. Message objects omit `mentionIDs` when empty. Direct messages and contribution downloads exclude this field.

Owners and members set their own channel reaction with `like`, `celebrate` or `eyes`. Send the string `true` to add or `false` to remove. Repeating the request leaves the same state. Any current workspace member can list groups in channel order. Each group contains a message `id` and three arrays of workspace member references named `like`, `celebrate` and `eyes`. Only messages with reactions appear. Start with empty `after`, continue with the last message ID and replace the snapshot on refresh to catch removals. Direct messages are excluded.

With `scope` set to `mentions`, the session determines the recipient. Entries contain `channelID`, `id`, `parentID`, `authorID`, `body` and `createdAt`, newest first. Start with an empty `after`. Continue with the last entry’s `channelID/id` in that workspace. Refresh from the beginning for new mentions.

All active workspace roles can list channels and messages. Pages are oldest first, with replies in the same stream. Start with an empty `after` and set `limit` to a decimal string from `"1"` through `"100"`. Pass the last returned ID as `after` on the next request to the same list. An empty array means there are no more records yet. Read both lists with the same session and check the workspace before displaying a response.

Owners and members can turn a message or reply into a ticket. Send the reviewed ticket text as `body` (1 to 32,768 UTF-8 bytes, excluding blank inputs). A source can have only one ticket. If another writer created it first or a request ended without confirmation, refresh the ticket list before retrying. The service never replaces that writer’s text during creation.

Any active member, including a viewer, can list tickets using the same pagination fields as channels. Ticket objects contain `id`, `body`, `version`, `status`, `priority`, `assigneeID`, `channelID` and `messageID`. The last two are empty for independent tickets. Use `/api/tickets/source` with a linked ticket ID to read the channel, original message and top-level thread message. For a top-level source, `message` and `root` are identical. Edits keep the original link.

Include `channelID` to list only tickets linked to posts and replies in that channel. Each entry has `id`, `messageID`, `status` and `excerpt` (the first 96 characters of the ticket text). Use the last ticket ID as `after` within the same workspace and channel. Refresh from the start to see changes to earlier tickets. Opening the ticket requires a fresh authorized read. Direct conversations cannot be used as channels.

### Direct messages

Select someone else by their exact workspace directory ID. Open returns the existing conversation or creates one for the two current membership periods. Both people must be active owners or members to open or send. A downgrade to viewer preserves access to existing history through list and messages but blocks sending for both participants. An owner outside a conversation gets no special access.

List returns only the caller’s accessible pairs. Each contains the conversation `id` and the other person’s `memberID`. Messages contain the fields returned by send. Body limits match channel messages. Start either list with an empty `after` and a decimal string `limit` from 1 to 100. Use the last returned ID as the next cursor for that same list. Records are ordered by creation. A cursor from a different conversation is denied.

Removing either person makes the old conversation unavailable to both. Rejoining permits a new conversation with no prior messages. On denial, clear private content and drafts and refresh access. Never attach unsent text to a new conversation ID. Direct posts are excluded from channel history, ticket sources, workspace usage counts and contribution exports. See [retention and recovery](README.md#private-conversations).

### Invitation requests

The current session supplies the requester identity. Provide only a workspace UUID at creation. A valid UUID is accepted without disclosing which workspaces exist. The response contains a single-use random code, a separate confirmation reference and an expiration timestamp. Keep both values out of logs, URLs and persistent client storage. The requester can revoke the request before use. Creating another request replaces the previous one for this account. Sign-out or session expiry invalidates a pending code.

Only a current owner of the requested workspace may read the reference. [Compare the reference separately](BROWSER.md#request-an-invitation) before confirming with the exact code, reference and selected role. Confirmation atomically consumes the request and creates an ordinary invitation for that signed-in identity. Duplicate confirmation is denied. If the result was uncertain, ask for a new request. A replacement invitation supersedes the previous pending invitation in that workspace.

The existing invitation preview, revocation and explicit acceptance endpoints apply. The code and reference grant no membership and cannot substitute for an invitation ID. A valid invitation still requires the intended identity, current owner authority and an available seat.

### Export your contributions

An active member, including a viewer, can export their own display name and authored posts and replies in one workspace. The session selects the author. Each row contains `channelID`, `id`, `parentID`, `body` and `createdAt`. Top-level posts have an empty `parentID`. The service includes only the reference to a reply’s parent. It never expands a conversation or returns other members’ names, sign-in identifiers or permissions.

1. Start with empty strings for both cursor fields. Set `limit` to a decimal string from 1 to 25.
2. Continue with the last returned row’s `channelID` and `id` as `afterChannelID` and `afterMessageID`. Both values must identify a post by the current person in this workspace. Stop on a short page.
3. Each page checks the session and membership again. On access loss, stop and clear any partial export. Do not continue under another session or workspace.

Messages sort by channel ID and then by position within the channel. This is a live read. New posts to earlier channels can be missed while paging. Restart from the first page for a fresh export. Protect downloaded text because it can contain sensitive information supplied by the author.

### Names in a workspace

Any active member, including a viewer, can read the current directory and change only their own name. Each entry contains an opaque workspace-specific `id`, a voluntary `name`, the current `role` and a boolean `self`. Use the same pagination as assignment choices. Names can repeat or be empty. Render them as untrusted text and distinguish people by reference. Never use a display name to authorize an action.

Send the exact name last read as `expectedName`. A mismatched name returns HTTP 409. Read the current entry before retrying. A new name can contain up to 60 Unicode code points without surrounding whitespace, control characters, bidirectional controls or line separators. Send an empty string to clear the name.

Use the current workspace directory to label message `authorID` and ticket `assigneeID` values. A rename changes the display across old messages and assignments. Removed members disappear from the directory. Keep the opaque reference as a fallback. Discard names when switching workspaces or losing access.

### Ticket assignments and activity

Any active member can view assignment choices and ticket activity. Both take an empty `after` for the first page and a decimal string `limit` from 1 to 100. Continue with the last entry’s `id` until a short page. Use a new first page after changes.

- Assignment choices include only active owners and members, ordered by opaque workspace-specific `id`. Each entry includes `name`, `role` and a boolean `self`. Another workspace’s ID cannot be used. Previously assigned IDs can outlive eligibility.
- Owners and members can save all three fields together. Set `assigneeID` to an eligible choice, keep the existing assignment or send an empty string to clear it. Use `backlog`, `in_progress`, `review` or `done` for status and `low`, `normal`, `high` or `urgent` for priority. New tickets start unassigned with normal priority in the backlog.
- Activity includes the current fields and version plus events in save order. Each event has a string `id`, timestamp `at`, boolean `created` and `changes` containing string `field`, `from` and `to` values. Creation records initial values. Older tickets have no invented creation event. Text edits and identical saves add no events.

Triage and text edits share one version. Send the exact `version` that accompanied the text when editing began. Every successful save returns a new version, even if the text is unchanged. A missing or malformed version returns HTTP 400. An authorized editor who submits an outdated version gets HTTP 409 with only an error message. Keep their draft in memory, read the ticket again and compare it with the new text. Save again only after the editor reviews the changes and chooses to submit against the new version. If access is denied, stop and clear the workspace view.

Errors return one `error` string. HTTP 400 indicates malformed input or an unknown operation. HTTP 403 covers invalid evidence, missing or stale credentials, unavailable records and denied access. HTTP 503 indicates an unavailable service or an uncertain write. Check the current state before retrying a write.

## Verification and remaining gates

With PostgreSQL tools on PATH, run `go test -race -count=1 -run '^TestHTTPS' .` inside this directory. The tests use a temporary PostgreSQL cluster, loopback TLS and independent cookie jars. The identity fixture exists only in test code.

Keep public access disabled. Launch still needs a real identity provider and proof exchange, invitation delivery and confirmation, account recovery and remote revocation controls, rate limits, trusted TLS infrastructure, safe monitoring, protected backups and an independent recovery rehearsal. Staging grants no agent, billing or publishing authority.

## Workspace directory migration

Apply [007](migrations/007_workspace_directory.sql) once as the migration owner inside a transaction on staging schema version 6. The function grants only the runtime role access to the current session’s directory. To roll back, disable the list operation and restore the previous application. The additional function can remain unused.

## Optional staging runner presence

Only the [disposable staging service](STAGING.md#check-a-local-runner-connection)
wires this in-memory capability. The regular signed-in owner routes use
the JSON, session and same-origin checks above.

| POST path | Required string fields | Success |
| --- | --- | --- |
| `/api/runners/list` | `workspaceID` | `runners` array for this workspace |
| `/api/runners/approve` | `workspaceID`, `project`, `reference` | Empty object, once per pending connection |
| `/api/runners/revoke` | `workspaceID`, `project`, `reference` | Empty object, closes a pending or approved connection |

The separate CLI-only `POST /stage/runner` requires pinned loopback TLS,
`Content-Type: application/json` and `X-Workngn-Runner: 1`. It rejects
browser origins, cookies and authorization headers. Its only input is
`workspaceID` and `project`. Unknown workspace IDs also receive a pending
stream so this endpoint cannot enumerate teams. The newline-delimited
JSON stream and owner list contain the requested scope, a server-generated
public `reference`, `status` (`pending`, `enrolled` or final `ended`) and
`until` in UTC. Treat a stream failure or timeout as immediate disconnect.
No persistent pairing, task grant, agent identity or result is conveyed.

### One supervised offline checklist

The status-only protocol above remains available. The staging runner
opts into checklist support with `X-Workngn-Runner: 2` on HTTP/1.1. It
sends the same initial object followed by a newline and keeps that single
outbound request open. Later request and response frames use one JSON
object per line. A closed stream has no resume or replay mechanism.

Three more session-protected owner POSTs accept the exact connection scope
(`workspaceID`, `project`, `reference`) with these additional string fields.

| POST path | Additional fields | Effect |
| --- | --- | --- |
| `/api/runners/offer` | `ticketID`, `version`, `body`, `action` | One matching ticket revision, action `offline-checklist-v1` only |
| `/api/runners/review` | `ticketID`, `version`, `requestID`, `result`, `decision` | Match the exact returned checklist and mark it `reviewed` or `discarded` |
| `/api/runners/save` | `ticketID`, `version`, `requestID`, `result`, `decision` | Require `save-to-ticket` after review and save the exact checklist |

Only the enrolling owner session can offer, inspect or review the task.
An owner with another session can still revoke the connection. The
runners list adds `checklists` and a `task` snapshot when available.
The task includes its unique `id`, action, ticket ID, version, text,
status and UTC deadline while active. The enrolling owner can see
the result during review and after marking it reviewed until the original
deadline. Discarded, expired, saved and stale states omit it.

The runner returns an explicit `approve` or `deny` decision with `id`,
`action`, `ticketID` and `version`. Only after checking ownership, the
active connection, expiry and exact ticket revision again does the server
send a fresh ten-second challenge on that same connection. The runner
echoes it once alongside the same scope, decision `result` and the
deterministic checklist. The owner API does not expose the challenge.
The service checks the same authorization and ticket revision when
validating the result and on owner review. Edited tickets, malformed
frames and repeated decisions cannot authorize another execution.
The enrollment and authorization are never persisted.

### Saved checklist history

Apply migration 015 before using these routes. The owner must explicitly
save the reviewed result while the enrollment, session, request and ticket
version still match. Review alone makes no persistent copy. The save
returns an empty object. It creates at most one immutable entry for the
workspace, ticket and version. A matching retry on the same connection
preserves the first timestamp and owner. The database also verifies the
checklist against the current locked ticket. No ticket update, change
event, direct message or channel post is generated.

Any current ticket reader can POST to `/api/tickets/checklists` with
`workspaceID`, `ticketID` and `before` (empty on the first page, then the
last returned entry ID). The response contains the ticket’s current
`version` and up to five `entries` newest first. Each has `id`, `version`,
`at`, workspace-local `memberID` and `result`. Compare versions before
display. Older checklists remain readable after edits and runner
disconnects. Removing workspace access prevents future reads. This history
is shared ticket content and is excluded from personal contribution exports.

## Close your team account

Requires migration 016 and the regular authenticated same-origin POST
protocol. Neither route accepts a target user. Only the current account
can be closed.

1. POST `/api/account/review` with `{}`. The response includes the count
   `memberships`, an array `blocking` of sole-owner workspace IDs and
   names, and `expiresAt`. If no workspace is blocked it also includes a
   single-use `confirmation` valid only in this session for up to two
   minutes. A new review replaces the previous one. Keep it in memory.
2. After explicit confirmation POST `/api/account/close` with the exact
   `confirmation` and `phrase` set to `CLOSE`. A stale membership or role
   returns 409 and consumes the review. Invalid or expired references
   return 403. Repeat the review before any retry. On success both
   cookies expire and the response is `{}`.

The transaction rechecks sole ownership, ends every session and active
membership for this identity on this server, clears workspace display
names and withdraws outstanding invitations to or from this account.
Both sides lose access to previous direct conversations. Closing is
irreversible. The database retains the issuer and subject binding to
deny future sign-ins, plus shared messages, assignments, tickets,
history and inaccessible direct messages. Backups and stored records
have no automatic erasure schedule. Operators with database or backup
access may still read these records. No external sign-in account or
personal workspace changes. A closed account cannot download exports.

## Transfer workspace ownership

Migration 017 enables these same-origin, authenticated POSTs. Every
request includes `workspaceID`. Use workspace-local member references
from the directory. Do not send provider identifiers.

- `/api/ownership/review` also takes `memberID`. Pass an empty string
  to check for an existing offer. A member sees `incoming` or `none`.
  An owner sees `choose`, `outgoing` or `busy` if another owner has an
  offer in progress. Viewers see `none`. To review a new offer, the
  owner passes the active member’s reference and receives `proposed`.
- Only `proposed`, `incoming` and `outgoing` reviews return more than
  `state`. Compare `name`, `workspaceID`, `ownerID`, `ownerName`,
  `memberID` and `memberName` before making a decision. An existing
  offer includes `expiresAt`. Keep the session-bound `confirmation`
  in memory only. It expires at `confirmBefore` within two minutes.
  Opening another ownership review replaces it across this session.
- Send only `workspaceID` and `confirmation` to the decision route.
  The owner uses `/api/ownership/offer` to send or
  `/api/ownership/cancel` to withdraw. The recipient uses
  `/api/ownership/decline` or `/api/ownership/accept`. Success returns
  an empty JSON object. A stale or invalid review returns 403. Check
  the current offer and roles before retrying any uncertain action.

One offer per workspace may remain active for 24 hours, including
through sign-out. The database rechecks roles, display names, membership
revision and the exact offer under a workspace lock. Either party’s
removal, role change, display name change or account closure invalidates
the offer. Acceptance promotes the recipient and demotes the sender in
one transaction and revokes pending invitations issued by that sender
in this workspace. No other owner loses access. Membership periods and
direct messages continue. Exclude ownership offers and sessions from
backup recovery.
