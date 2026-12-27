# Browser checks

Use a disposable non-root Mac worker with Homebrew, Node.js 24.24.0, npm, Go from [go.mod](../../go.mod), a C compiler for race detection and matching PostgreSQL client and server tools. Use `brew install postgresql@19` if no PostgreSQL server tools are installed. No database service, accounts or credentials are needed. The team check starts a temporary PostgreSQL cluster and an HTTPS server on loopback.

The Mac Go job finishes the Go race suite and headless desktop checks before running the browser journeys. To replay the personal and checkout journeys plus the team browser walkthrough from the repository root, run these commands in Bash.

```bash
set -eo pipefail
prefix="$(brew --prefix)"
bindir="$prefix/opt/postgresql@19/bin"
test -x "$bindir/pg_ctl"
export PATH="$bindir:$PATH"
postgres --version

scratch="$(mktemp -d)"
export NODE_PATH="$PWD/tools/browser-ci/node_modules"
export PLAYWRIGHT_BROWSERS_PATH="$scratch/browsers"
npm ci --prefix tools/browser-ci --include=dev --ignore-scripts --no-audit --no-fund
"$NODE_PATH/.bin/playwright" install chromium webkit

go build -o "$scratch/workngn" .
node --test tools/browser-ci/mac-checks.test.cjs
node tools/browser-ci/mac-checks.cjs "$scratch/workngn"
(
  cd hosted
  go mod download
  go mod verify
  go test -race -tags teamsmoke -count=1 -v -run '^TestTeamBrowserWalkthrough$' . | tee "$scratch/team.log"
  grep -q '^--- PASS: TestTeamBrowserWalkthrough ' "$scratch/team.log"
)
```

The scheduler runs at most two independent scripts at once on the same runner. It keeps the Git-heavy checks in sequence and overlaps them with personal and planning journeys. Each script keeps its own disposable folders and loopback servers. The first failure stops scheduling new scripts and fails the step after the other active script finishes cleanup. Both Chromium and WebKit still run. Each completion reports elapsed time. To isolate a failure, rerun that script with Node. For `personal-journey.cjs` pass `"$scratch/workngn"` before any logged mode flag.

The Mac team bridge and remaining hosted checks run separately after these journeys. The [team check](../../hosted/BROWSER.md) uses separate browser identities. The final check requires the tagged test to pass even if a renamed test would otherwise leave no matches. Both paths use absolute browser and module locations because the database fixture changes the home directory.

The npm manifest and lockfile here serve only these checks. The app and preview archives do not need Node.js. Remove the temporary directory printed by `echo "$scratch"` and the test-only `tools/browser-ci/node_modules` directory when finished.
