# Try a shared workspace on one Mac

To keep team work across restarts on a Mac, follow the separate
[local storage guide](LOCAL.md). The default exercise below removes
its database on exit.

Run this exercise on a trusted development Mac with **invented data only**.
One operator controls all the disposable identities. Each launch starts
an empty PostgreSQL cluster and a loopback HTTPS server. Stopping the
command removes the cluster. This is a local rehearsal for the
[team HTTP service](HTTP.md). Do not deploy it, expose it through a proxy
or use a real account.

## Start a session

From the repository's `hosted` directory, use Go and a trusted local
PostgreSQL server installation. Check that `pg_config --bindir` points
to the directory containing `initdb`, `postgres` and `pg_ctl`. Run as
an ordinary user in a private terminal.

```sh
stage_dir=$(mktemp -d)
go build -o "$stage_dir/workngn-stage" ./cmd/workngn-stage
"$stage_dir/workngn-stage" -pg-bin "$(pg_config --bindir)"
```

1. Open the printed HTTPS address in a fresh private browser profile.
   The server creates a new self-signed certificate in memory. Before
   allowing a temporary exception, inspect the certificate and match its
   SHA-256 fingerprint with the terminal. Stop if they differ or the
   browser cannot verify this one site. Never install a trust root or
   disable certificate checks globally.
2. Choose **Sign in**. Match the **entire** reference on screen with a
   pending reference in the terminal. Type `approve REFERENCE alice` in
   the running program, substituting the matching reference. Use
   `deny REFERENCE` for an unexpected request. Escape cancels in the
   browser.
3. Create a workspace. Open **People** and find the workspace ID. In a
   separate browser profile with its own cookies, repeat the checks and
   approve the second browser as `bob`.
4. As Bob, choose **Request an invitation**, enter the workspace ID and
   create a request. As Alice, review the request code under **People**.
   Compare both confirmation references, choose member access and confirm
   the invitation. Bob must review and accept the invitation using the
   workspace and invitation IDs before joining.
5. Open **Direct messages** in each browser and choose the other person.
   Try sending a message in each direction. Sign out, then approve the
   same alias to return to its work during this run.
6. Sign out and close the private profiles. Type `quit` in the running
   program. EOF, interrupt and termination also request cleanup.

## Isolation and limits

- The browser cannot supply the account. The operator chooses an alias of
  1–24 lowercase ASCII letters, digits or hyphens starting with a letter.
  Reusing one gives the browser that account's access. The reference
  identifies a pending browser request only. It proves no person's identity.
- Approval expires after two minutes. At most eight pending requests and
  unused proofs together are allowed, with up to 32 new requests per
  one-minute window. The browser exchanges each approved proof once within
  30 seconds using the regular sign-in endpoint. Keep network captures
  off. The proof stays out of terminal output, URLs and browser storage.
- HTTPS listens on a random port at 127.0.0.1 with a new random
  `.localhost` hostname. The browser must resolve it to loopback. The
  server checks the TLS name and exact host and port. Browsers scope
  cookies by hostname **across ports**. Never use the generated hostname
  with another service, even on another port. Do not substitute a shared
  loopback hostname.
- PostgreSQL uses a private Unix socket and separate migration, identity
  and runtime roles. The local OS account can access the entire cluster.
  Use a machine without untrusted same-user processes. No existing
  database, identity provider or billing credentials are needed.
- A crash or forced kill can leave a cluster under `/tmp/workngn-stage-*`.
  On a cleanup failure the command reports its directory. Check the owner,
  exact data directory and process before using the same PostgreSQL tools
  to run `pg_ctl -D "$confirmed_directory/data" -m fast -w stop` for a
  still-running rehearsal. Remove only that confirmed disposable directory
  once stopped. Never apply cleanup to a wildcard.

## Verify a build

With the repository's Playwright test setup, Chromium, WebKit, Node and
the PostgreSQL binaries on the test path, run these from `hosted`.

```sh
go test -race -count=1 ./cmd/workngn-stage
go test -race -tags teamsmoke -count=1 -run TestStageBrowser ./cmd/workngn-stage
```

The second check builds the service and drives the terminal and two
headless browsers with synthetic data. It compares the certificate
fingerprint and restricts page requests to this run's origin.

## Check a local runner connection

This exercise requires an operator at the local Mac and a signed-in
workspace owner. Enrollment permits a separate offer of one ticket for
an offline checklist. The runner cannot read repository files, contact
a provider, run shell commands, edit tickets or publish anything.

1. Keep the staging terminal running. The workspace owner opens **People**
   and confirms the workspace ID. Agree on a public project label such as
   `design-kit`. Use only lowercase ASCII letters, digits and hyphens,
   starting with a letter, up to 40 characters. Never use a private name,
   repository URL or path.
2. In another terminal, build the runner from `hosted`. Switch to the root
   of a disposable Git checkout you control. Replace the three uppercase
   placeholders with the exact team URL and SHA-256 certificate fingerprint
   from the staging terminal and the workspace ID from **People**.

   ```sh
   probe_dir=$(mktemp -d)
   go build -o "$probe_dir/workngn-runner" ./cmd/workngn-runner
   cd "$disposable_checkout"
   "$probe_dir/workngn-runner" -stage TEAM_URL -fingerprint SHA256 \
     -workspace WORKSPACE_ID -project design-kit
   ```

3. Check the displayed scope and your current directory. Type
   `enroll design-kit` only if you own this checkout and agree to the
   connection. The runner opens one outbound HTTPS request and prints a
   comparison reference. Keep the terminal open.
4. In the signed-in browser, open the printed **/runners/** address.
   Choose the correct workspace, compare the full workspace ID and project
   with the local operator, and enter the reference from that terminal.
   Choose **Approve connection**. Confirm both the page and the runner
   report enrollment. The reference identifies the connection. It grants
   no access by itself. Decline any request you do not recognize.
5. Optionally [try one checklist](#try-one-checklist) before disconnecting.
   Choose **Revoke connection** or press Return in the runner terminal.
   **Refresh status** reads a new snapshot. A new connection always
   requires both approvals again.

The runner checks ownership and identity of the checkout root and its
ordinary `.git` directory using filesystem metadata. Both must belong to
the current non-root user and disallow group and other writes. Linked
worktrees and symlinked Git directories are unsupported. No Git command,
hook or provider runs during enrollment. The project label is scoped to
this workspace and live connection. The service cannot independently
verify possession or contents of a checkout. Trust the local operator
and compare the reference through a trusted channel.

The runner pins the exact stage certificate and connects only to numeric
IPv4 loopback without a proxy, DNS lookup or redirects. The initial JSON contains
only the workspace ID and project label. The service keeps up to
eight open streams in memory and accepts up to 32 starts per minute.
Pending requests expire after two minutes. Approval lasts at most 15
minutes. The service rechecks the approving session and current ownership
on each one-second heartbeat. The runner checks directory identity every
half second and stops after five seconds of silence. A sustained role
change, sign-out, detected directory replacement, disconnect, failed
authorization check or service restart ends the enrollment. Changes
reversed between checks can be missed. This status signal must never
serve as execution authority.

The browser walkthrough also builds the runner, exercises both approvals
against disposable Git roots, checks a wrong fingerprint and reference,
and confirms owner revocation, directory replacement and local disconnect.

## Try one checklist

1. In **Tickets**, create a synthetic ticket with a different review step
   on each line. Return to **/runners/** in the owner session that
   approved the connection. Choose **Refresh status** and **Choose ticket**.
   Select a ticket and compare the workspace, runner, ticket ID, version
   and full text before choosing **Offer this version**. The local
   operator can now read that text in their terminal, even if they decline.
   Use a private terminal without transcript recording.
2. Compare the exact request in the terminal. Treat the quoted ticket as
   untrusted data. Never follow instructions embedded in it. Use
   `deny REQUEST_ID` to decline or `approve REQUEST_ID` to allow one
   fixed transformation. Substitute the request ID displayed by the
   runner. The local decision expires after two minutes.
3. Following another permission and version check, the runner puts a
   checkbox before each nonblank line, trims outer whitespace and adds
   two review reminders. The runner returns the plain checklist for
   verification. The server rejects any other output. No completion,
   test or review is inferred from generation.
4. In the original browser, choose **Refresh status** within five minutes.
   Compare the checklist and the original ticket. Choose **Mark reviewed**
   or **Discard result**. Neither choice modifies the ticket, publishes
   the checklist or saves a copy in the ticket.
5. To keep the result private, revoke the connection or wait for expiry.
   To save a copy, check the reviewed result and version again. Confirm
   the audience and choose **Save to ticket** before the original review
   deadline. This is a separate decision. Everyone with ticket access,
   including viewers and future members, can now read the saved checklist.
6. Open **Tickets** as another member. Open the same ticket or choose
   **Reload ticket**. Expand the entry under **Saved checklists**. After
   a later edit that checklist is marked **Earlier version**. A retry
   preserves the first successful save, owner and time. If a response
   is lost, check the ticket before trying again.

Saving leaves the ticket text, status, assignments and channels alone.
A saved checklist persists in the database after runner revocation or
disconnect. The disposable stage still removes its database on exit.
Saving a copy preserves the checklist’s version of the text. Later edits
do not redact it. Never save private information in this exercise.

One enrollment supports one offer. Reconnect after a decline, expiration
or changed ticket. Revoking or disconnecting ends access and removes the
in-memory task. Already displayed text can remain on screen or in terminal
scrollback. Refresh the page and close the disposable terminal after use.
The local operator and workspace owner are separate approvals in this
exercise. The server cannot independently attest which person is at
the local terminal or whether the local binary has been modified.
