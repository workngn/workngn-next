# Hosted ticket storage

This staging module exercises the [workspace policy](../internal/hosted/access.go) against PostgreSQL. It adds no network endpoint. The local app still builds with the root Go module alone.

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

## What the rehearsal proves

1. Apply [migration 001](migrations/001_tickets.sql) in one transaction on an empty database. Seed invented users and create a ticket through the adapter.
2. Back up the schema and data in custom format, excluding session rows. Exercise ticket create, edit and read, including two tenants using the same ticket ID, overlapping requests, rollback on a failed commit and revocation while a request waits for a row lock.
3. Restore the snapshot to a different database in the disposable cluster. Confirm that the previous session cannot read the restored ticket. Issue fresh fixture sessions, verify the saved text and repeat the access checks.

## Integration boundaries

Only a trusted server may select a session row from verified sign-in. Never take that reference directly from a request body or treat a workspace ID as authentication. Each operation calls the workspace policy inside a new read-committed transaction and holds session and membership locks through commit. Every ticket lookup and mutation uses both workspace and ticket ID. Concurrent edits serialize and the last committed text wins. Callers must reconcile an uncertain commit before retrying a write.

The fixture uses an administrative database role. Policy enforcement here belongs to the adapter. Before deployment, define restricted database roles, authenticate requests, protect backups, reconcile membership changes made after a backup and test recovery on independent infrastructure. Excluding sessions forces fresh sign-in but cannot recover a role revocation made after the backup. No billing, agent execution, publishing or live service is enabled.
