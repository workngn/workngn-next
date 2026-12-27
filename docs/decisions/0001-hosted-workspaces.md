# Hosted workspace access

Proposed for the hosted service in [#8](https://github.com/workngn/workngn-next/issues/8). The local app stays on loopback. This change defines a Go policy and tests it with simulated records. It does not expose a service.

## Workspace and identity

A workspace is one tenant. Use its immutable ID in every membership, project, ticket, result, audit entry and job. Require workspace-qualified primary and foreign keys. Two workspaces may both display ticket WNG-1. Scope queries, caches, event subscriptions and background jobs to the workspace before reading data.

The hosted service will verify sign-in through an identity provider and map the verified issuer and subject to an internal user ID. Use an opaque, expiring server session. Resolve it again for every operation, including after a role change or revocation. Never trust a browser-supplied user ID, email address, role or plan. The local app's workspace ID only detects a stale tab.

## Access decisions

| Action | Viewer | Member | Owner |
| --- | --- | --- | --- |
| Read a workspace or its tickets | Yes | Yes | Yes |
| Create a ticket or edit its text | No | Yes | Yes |
| Manage workspace membership | No | No | Yes |

Only a successful check by [the access policy](../../internal/hosted/access.go) permits the named action. A ticket edit cannot change its workspace, start a run, approve a result or publish a commit. Keep those commands separate. Unknown actions and roles are denied.

Resolve the current session, active membership and ticket in one request transaction. Use the same workspace and ticket keys for the protected operation. Serialize changes to membership and session revocation with protected writes. Recheck on retries. Return the same denial for missing and inaccessible tickets. If storage is unavailable, stop without granting access. Before shipping, test these guarantees with concurrent requests against the real database.

## Billing and local execution

Keep the billing account linked to one workspace on the server. Verify and deduplicate payment events before updating entitlements. Spending requires separate authority, an active entitlement and an atomic budget reservation for the job. A paid plan grants no membership. Membership alone cannot incur charges.

A local runner pairs with one workspace and initiates its own outbound connection. It must check a short-lived job grant bound to the runner, workspace, project, ticket, base commit and allowed action. Reject replay and recheck revocation before starting. The computer owner separately approves the local checkout, provider and spending limit. Provider credentials stay on that computer. Return only approved results. Publishing requires separate review of the exact commit and a repository-scoped GitHub grant.
