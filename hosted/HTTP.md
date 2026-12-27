# Shared workspace HTTPS protocol

This adapter is for isolated staging tests. It starts no listener. The [local app](../README.md) does not use this service.

## Trusted boundary

Configure `hosteddb.API` with all three fields before serving requests.

- `Gate.Host` is the trusted host with any non-default port. Set it from configuration. Never infer it from request or forwarding headers.
- `Issuer` has a separate identity database pool and a trusted server-side verifier. The verifier consumes sign-in evidence and checks the issuer, audience, signature, expiry and replay protection. Only the verified issuer and subject identify the actor.
- `Store` uses the restricted runtime pool described in [database setup](README.md#database-roles-and-migration). Neither pool may own the schema or bypass row policies.

Serve the handler over direct HTTPS on a dedicated origin. All requests use POST, including reads. Require the exact HTTPS Origin and accept only same-origin fetches when the browser provides fetch metadata. Send a single UTF-8 JSON object with `Content-Type: application/json`. Every field in the table is required and has a string value. Extra fields, duplicates, query strings and bodies over 256 KiB are rejected. All responses are JSON with caching disabled.

## Browser session

Exchange the trusted sign-in proof once. The server sets a secure, HTTP-only, strict SameSite cookie named `__Host-workngn` on the root path with no Domain attribute. Keep the separate returned `csrf` value in memory and send it in `X-Workngn-CSRF` on every subsequent request. Never put evidence, cookies or request values in URLs, storage, diagnostics or logs.

Sign-out revokes the server session before clearing the cookie. Discard the in-memory value. If a page reload loses that value, sign in again. The old session expires within an hour. Clearing a cookie alone does not revoke it. The service rechecks access for each operation. Removing a member blocks subsequent access to that workspace even while their session remains valid elsewhere.

## Requests

Success returns HTTP 200. A dash in the response column means an empty object.

| Path | Request fields | Response fields |
| --- | --- | --- |
| `/api/sign-in` | `proof` | `csrf` |
| `/api/sign-out` | Empty object | — |
| `/api/workspaces/create` | `name` | `workspaceID` |
| `/api/invites/create` | `workspaceID`, `recipientIssuer`, `recipientID`, `role` | `inviteID` |
| `/api/invites/revoke` | `workspaceID`, `inviteID` | — |
| `/api/invites/accept` | `workspaceID`, `inviteID` | — |
| `/api/members/remove` | `workspaceID`, `recipientIssuer`, `recipientID` | — |
| `/api/tickets/create` | `workspaceID`, `ticketID`, `body` | — |
| `/api/tickets/read` | `workspaceID`, `ticketID` | `body` |
| `/api/tickets/edit` | `workspaceID`, `ticketID`, `body` | — |

Invitation roles are `member` and `viewer`. The recipient fields identify the intended invitee or member. An invitation ID alone grants no access. Only the intended identity can accept it while it remains active. Ticket IDs are scoped to their workspace. Bodies accept 1 to 32,768 UTF-8 bytes. Concurrent ticket edits use the last committed value.

Errors return one `error` string. HTTP 400 indicates malformed input or an unknown operation. HTTP 403 covers invalid evidence, missing or stale credentials, unavailable records and denied access. HTTP 503 indicates an unavailable service or an uncertain write. Check the current state before retrying a write.

## Verification and remaining gates

With PostgreSQL tools on PATH, run `go test -race -count=1 -run '^TestHTTPS' .` inside this directory. The tests use a temporary PostgreSQL cluster, loopback TLS and independent cookie jars. The identity fixture exists only in test code.

Keep public access disabled. Launch still needs a real identity provider and proof exchange, invitation delivery and confirmation, session recovery and revocation controls, rate limits, trusted TLS infrastructure, safe monitoring, protected backups and an independent recovery rehearsal. Staging grants no agent, billing or publishing authority.
