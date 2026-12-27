# Try a shared workspace on one Mac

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
