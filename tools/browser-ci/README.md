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

The scheduler runs 18 journeys in two lanes on one Mac. It keeps the Git-heavy checks in sequence and overlaps them with personal and planning journeys. Each script uses disposable folders and loopback servers. The first failure stops new work and fails the step after the other active script finishes cleanup. Each completion reports elapsed time.

To repeat a check in headless Chromium and WebKit, run the logged script from the repository root. Pass the absolute helper path to the personal, agent library and offline planner scripts. The workspace scripts build their own helpers. For `personal-journey.cjs`, put the logged mode flag after the path and run each mode separately.

```bash
node tools/personal-onboarding.cjs "$scratch/workngn"
node tools/personal-navigation.cjs "$scratch/workngn"
node tools/agent-library.cjs "$scratch/workngn"
node tools/offline-planner.cjs "$scratch/workngn"
node tools/workspace-sprints.cjs
node tools/personal-journey.cjs "$scratch/workngn" --history
node tools/personal-journey.cjs "$scratch/workngn" --activity
node tools/workspace-plans.cjs
```

- Onboarding checks keyboard navigation from an empty workspace to the Create ticket dialog at widths of 1160, 390 and 320 pixels.
- Personal navigation and the agent library run at the same three widths. The offline planner checks saved work after a restart. Sprint planning covers simultaneous edits in two windows, unfinished work carried forward and reopening a sprint.
- The history journey uses the simulated CLI to interrupt a revision, recover earlier choices after restart, require fresh approval and check what remains visible offline. The default journey, `--supervision` and `--goals` also run.
- The activity journey checks the Agents screen across two projects. It stops a simulated run, recovers interrupted choices and rejects stale controls.
- The planning journey reopens saved Board and List views and checks that changes in another window preserve the current search and keyboard focus.

The [native upgrade test](../../desktop/macos/README.md#run-the-macos-ci-checks-locally) runs earlier in `desktop/macos/test.sh --headless`. It checks read positions and goal history across backup, restore and restart with the packaged helper.

The 25-minute macOS job limit covers setup, Go checks, the desktop build, browser journeys and team tests together. To estimate the browser portion, use the longer lane’s elapsed time. Adding both lanes would count overlapping work twice.

The Mac team bridge and remaining hosted checks run separately after these journeys. The [team check](../../hosted/BROWSER.md) uses separate browser identities. The final check requires the tagged test to pass even if a renamed test would otherwise leave no matches. Both paths use absolute browser and module locations because the database fixture changes the home directory.

The npm manifest and lockfile here serve only these checks. The app and preview archives do not need Node.js. Remove the temporary directory printed by `echo "$scratch"` and the test-only `tools/browser-ci/node_modules` directory when finished.
