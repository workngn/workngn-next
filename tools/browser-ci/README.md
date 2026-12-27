# Browser checks

Use a disposable non-root Mac worker with Homebrew, Node.js 24.24.0, npm, Go from [go.mod](../../go.mod), a C compiler for race detection and matching PostgreSQL client and server tools. Use `brew install postgresql@19` if no PostgreSQL server tools are installed. No database service, accounts or credentials are needed. The team check starts a temporary PostgreSQL cluster and an HTTPS server on loopback.

The Mac Go job runs both browser steps after checking the desktop app. To reproduce them from the repository root, run these commands in Bash.

```bash
set -eo pipefail
prefix="$(brew --prefix)"
for formula in postgresql@19 postgresql@18 postgresql@17 postgresql; do
  bindir="$prefix/opt/$formula/bin"
  if test -x "$bindir/initdb"; then break; fi
done
test -x "$bindir/pg_ctl"
export PATH="$bindir:$PATH"
postgres --version

scratch="$(mktemp -d)"
export NODE_PATH="$PWD/tools/browser-ci/node_modules"
export PLAYWRIGHT_BROWSERS_PATH="$scratch/browsers"
npm ci --prefix tools/browser-ci --include=dev --ignore-scripts --no-audit --no-fund
"$NODE_PATH/.bin/playwright" install chromium webkit

node tools/workspace-windows.cjs
(
  cd hosted
  go mod download
  go mod verify
  go test -race -tags teamsmoke -count=1 -v -run '^TestTeamBrowserWalkthrough$' . | tee "$scratch/team.log"
  grep -q '^--- PASS: TestTeamBrowserWalkthrough ' "$scratch/team.log"
)
```

The first check runs Chromium and WebKit against a fresh personal workspace. The [team check](../../hosted/BROWSER.md) uses separate browser identities. The final check requires the tagged test to pass even if a renamed test would otherwise leave no matches. Both paths use absolute browser and module locations because the database fixture changes the home directory.

The npm manifest and lockfile here serve only these checks. The app and preview archives do not need Node.js. Remove the temporary directory printed by `echo "$scratch"` and the test-only `tools/browser-ci/node_modules` directory when finished.
