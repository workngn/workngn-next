# Reopen a team exercise on one Mac

This optional staging mode keeps invented accounts and team content on
one trusted development Mac. The [disposable exercise](STAGING.md) is
still the default. Neither mode provides production sign-in, a hosted
account, billing, a public listener or synchronization with personal work.

**Use synthetic data only.** The operator can approve any registered
identity. Anyone with access to the Mac account can read or change the
database, including direct messages and backups. The local database
trusts connections through its private socket. Never share the Mac
account, proxy the service, point it at an existing database or use
real names, project data or credentials.

## Set up once

Use Go 1.27 and trusted PostgreSQL 19 tools on macOS. In a private terminal
under a non-root account, check that `pg_config --bindir` points to the
intended `postgres`, `pg_ctl` and `initdb`. Start in `hosted`.

```sh
umask 077
home="$HOME/Library/Application Support/Workngn Team Exercise"
mkdir -m 700 "$home"
pg=$(pg_config --bindir)
go build -o "$home/stage" ./cmd/workngn-stage
"$home/stage" -pg-bin "$pg" -local init -dir "$home/team" -accounts alice,bob
```

Stop on any error. Use a new private parent folder outside shared, synced
or repository storage. Use its physical absolute path without symlinks.
The parent, database and archives must remain accessible only to their
owner. Never edit files in `team/data`, move its WAL, or change its
configuration. Init and restore require a new destination. An interrupted
operation may leave an incomplete folder for inspection.

Pick 1–32 distinct aliases during init. Start each with a lowercase ASCII
letter, followed by at most 23 lowercase letters, digits or hyphens.
Each alias has an immutable, random identity in this database. The roster
is fixed. Keep an independent record of the intended aliases, workspace
IDs, roles, removals and account closures outside the backup. Never
reassign an alias. [Account closure](HTTP.md#close-your-team-account)
permanently blocks that identity, including after restart. The operator
cannot use `enable` to reopen it. The separate disposable exercise
discards its whole database when stopped.

## Start or resume

In a new terminal, set `home` and `pg` as above. Skip setup.

```sh
"$home/stage" -pg-bin "$pg" -local open -dir "$home/team"
```

1. Check the terminal says **Persistent local staging**. Use the newly
   printed HTTPS address, match its certificate fingerprint and compare
   the complete browser reference as in the [sign-in steps](STAGING.md#start-a-session).
   Never trust an old address. Each run has a fresh hostname, certificate,
   pairing requests and runner state. Startup invalidates existing sessions.
2. In the terminal enter `approve REFERENCE alice` only for the matching
   sign-in in your own browser. Reject anything unexpected with
   `deny REFERENCE`. Repeat for Bob in a separate browser profile.
   Unknown and suspended aliases cannot sign in.
3. On the first run create a workspace, record its ID from **People** and
   use [Request an invitation](BROWSER.md#request-an-invitation) for Bob.
   On later runs choose the saved workspace. Membership changes, messages,
   direct conversations, ticket history and saved checklists survive a
   normal restart. Pending invitations can remain valid until they expire.
4. Finish edits. Type `quit` in the terminal and wait for a clean exit.
   Close old browser tabs. Unsent drafts and unfinished runner offers
   cannot be recovered. Reopen with the same command.

## Suspend an account

For live membership removal use **People** in that workspace. To stop all
access, quit the service first. All roster changes and backup operations
require the server to be stopped. Each starts PostgreSQL privately for
that operation alone.

```sh
"$home/stage" -pg-bin "$pg" -local disable -dir "$home/team" -accounts bob
```

Suspension blocks new approvals, rotates direct conversation periods and
revokes pending invitations involving the account. It preserves workspace
roles, including an owner's, and the account can still appear in member
lists. Remove memberships separately if appropriate. Use `-local enable`
with the same arguments only after independently confirming the same
person and any retained roles. Earlier direct conversations stay sealed.

## Back up and test recovery

```sh
"$home/stage" -pg-bin "$pg" -local backup -dir "$home/team" -archive "$home/copy-01"
```

Keep each backup in a new private folder. It contains unencrypted content,
including old direct conversations and stable identity mappings. It
excludes sessions, memberships, ownership offers, invitations, pending requests and which
aliases can sign in. Checksums detect accidental changes. They cannot
authenticate an archive. Restore only a trusted logical backup from schema 15,
16, 17, 18 or 19 on PostgreSQL 19. Schema 19 includes channel reactions.
Earlier archives start with no reactions. Archives before schema 18 also lack mentions. Use the matching old binary to back up an older
directory before restoring into a fresh directory with this binary.
Reconcile owner changes independently. A transfer still awaiting acceptance
at backup time grants nothing. Suspending either participant invalidates
their pending offer. Never restore a live folder or a copy of
the cluster files.

Independently verify the current roster for **every** workspace. For
example, after checking that Alice is still the owner and Bob no longer
has access, replace `WORKSPACE_ID` with the recorded ID. This example
assumes Bob permanently closed his account. Supply all independently
verified closed aliases in `-closed`, separated by commas. Use `-closed -`
only after verifying there are no additional closures. Existing closure
records in the archive always apply. If closure records or identity
bindings are uncertain, stop recovery.

```sh
"$home/stage" -pg-bin "$pg" -local restore -dir "$home/rehearsal" \
  -archive "$home/copy-01" -closed bob -grants "WORKSPACE_ID:alice:owner"
"$home/stage" -pg-bin "$pg" -local open -dir "$home/rehearsal"
```

Supply a comma-separated list of `workspace:alias:role` entries, with
role `owner`, `member` or `viewer`. Every workspace needs a current owner.
Use `-grants none` only for a backup with zero workspaces, then explicitly
enable an account. Each grant requires a registered identity that had
signed in by backup time. Only named aliases regain sign-in access. No
previous membership periods return, so archived direct messages remain
inaccessible through the service even if both people rejoin. Verify
each role and compare channels, ticket history and checklists before
continuing. The original directory stays separate. Changes since the
backup are absent.

## If startup fails

A busy directory, stale `in-use` marker, existing `postmaster.pid`,
unexpected file permissions, changed settings, incompatible schema or
role drift can block startup. No automatic repair or upgrade runs.
Do not remove guard files or start a second database. Confirm the
exact directory and process with the operator using the matching tools.

```sh
"$pg/pg_ctl" -D "$home/team/data" status
```

If a previous service exited and left that exact cluster running, have
the operator stop it cleanly using the matching `pg_ctl`. Preserve the
entire directory and WAL. Use a previously verified backup in a fresh
folder. If there is no backup or the latest work is missing, keep the
original intact for PostgreSQL recovery by an experienced operator.
Never initialize over it.

## Verify on a Mac

Run from `hosted` with the trusted PostgreSQL 19 directory on PATH and the
project's headless browser test dependencies available.

```sh
go test -race -count=1 -tags teamsmoke -run '^TestLocal' ./cmd/workngn-stage
```

The tests use disposable folders. They cover browser approval, restart,
suspension, role and schema checks, damaged backups, explicit grants and
sealed conversation history.
