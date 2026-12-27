#!/bin/sh
set -eu
if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != "--headless" ]; }; then
    echo 'Usage: desktop/macos/test.sh [--headless]' >&2
    exit 2
fi
cd "$(dirname "$0")"
scratch=$(mktemp -d)
scratch=$(cd "$scratch" && pwd -P)
trap 'rm -rf "$scratch"' EXIT
xcrun swiftc -swift-version 5 Origin.swift Draft.swift DraftChannel.swift Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Tests/OriginTests.swift -o "$scratch/check"
"$scratch/check"
xcrun swiftc -swift-version 5 CodexExecutable.swift Tests/DiscoveryTests.swift -o "$scratch/discovery"
"$scratch/discovery" "$scratch/fixtures"
xcrun swiftc -swift-version 5 Origin.swift Draft.swift DraftChannel.swift Tests/DraftTests.swift -o "$scratch/draft-check"
"$scratch/draft-check" "$scratch/draft-fixtures"
xcrun swiftc -swift-version 5 TeamWindow.swift Tests/TeamTests.swift -o "$scratch/team-tests"
"$scratch/team-tests"
./build.sh "$scratch"
contents="$scratch/Workngn Next.app/Contents"
xcrun swiftc -swift-version 5 Origin.swift Draft.swift DraftChannel.swift Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Tests/TicketCopyTests.swift -o "$scratch/copy-check"
mkdir -p "$scratch/copy/checkout"
(
    export HOME="$scratch/copy" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null
    cd "$HOME/checkout"
    /usr/bin/git init -q -b main --template=
    /usr/bin/git -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm Initial --allow-empty
    "$scratch/copy-check" "$contents/Helpers/workngn" "$HOME"
    test -z "$(/usr/bin/git status --porcelain)"
)
xcrun swiftc -swift-version 5 -whole-module-optimization Origin.swift Draft.swift DraftChannel.swift \
    Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Tests/ActivityTests.swift -o "$scratch/activity-check"
activity="$scratch/activity"
mkdir -m 700 "$activity" "$activity/profile"
cp ../../internal/providers/testdata/codex.sh "$activity/mock"
chmod 700 "$activity/mock"
printf '%s\n' 'Workngn Codex profile v1' > "$activity/profile/.workngn-codex"
chmod 600 "$activity/profile/.workngn-codex"
env -i HOME="$activity" CFFIXED_USER_HOME="$activity" PATH=/usr/bin:/bin TMPDIR="$activity/" \
    "$scratch/activity-check" "$contents/Helpers/workngn" "$activity"
xcrun swiftc -swift-version 5 Backup.swift Tests/BackupTests.swift -o "$scratch/backup-check"
(cd ../.. && go test -v -count=1 -run '^TestDesktop(Backup|GitRestore)$' . -args \
    -desktop-helper "$contents/Helpers/workngn" -desktop-backup-test "$scratch/backup-check")
xcrun swiftc -swift-version 5 -whole-module-optimization Origin.swift Draft.swift DraftChannel.swift \
    Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Backup.swift \
    Tests/UpgradeTests.swift -o "$scratch/upgrade-check"
upgrade="$scratch/upgrade"
mkdir -m 700 "$upgrade"
env -i HOME="$upgrade" CFFIXED_USER_HOME="$upgrade" PATH=/usr/bin:/bin TMPDIR="$upgrade/" \
    "$scratch/upgrade-check" "$contents/Helpers/workngn" "$upgrade" "$PWD/Tests/Fixtures/personal-before-reads.json" \
    "$PWD/Tests/Fixtures/personal-before-sprints.json"
xcrun swiftc -swift-version 5 -whole-module-optimization Origin.swift Draft.swift DraftChannel.swift \
    Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Backup.swift Recovery.swift \
    Tests/RecoveryTests.swift -o "$scratch/recovery-check"
recovery="$scratch/recovery"
mkdir -m 700 "$recovery"
env -i HOME="$recovery" CFFIXED_USER_HOME="$recovery" PATH=/usr/bin:/bin TMPDIR="$recovery/" \
    "$scratch/recovery-check" "$contents/Helpers/workngn" "$recovery"
if [ "${1:-}" = "--headless" ]; then
    # Compile the desktop test entry point without starting AppKit or WebKit.
    xcrun swiftc -swift-version 5 App.swift Recovery.swift TeamWindow.swift CodexExecutable.swift Backup.swift Checkout.swift DraftBridge.swift Origin.swift Draft.swift DraftChannel.swift Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Tests/Smoke.swift -o "$scratch/smoke"
    cd ../..
    go test -count=1 -run '^TestDesktop(Lifecycle|Git|GitCodex|DraftLaunch)$' . -args -desktop-helper "$contents/Helpers/workngn"
    exit
fi
home="$scratch/disposable"
mkdir "$home"
touch "$home/qa-only"
plutil -replace CFBundleIdentifier -string ai.workngn.next.preview.tests "$contents/Info.plist"
xcrun swiftc -swift-version 5 App.swift Recovery.swift TeamWindow.swift CodexExecutable.swift Backup.swift Checkout.swift DraftBridge.swift Origin.swift Draft.swift DraftChannel.swift Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Tests/Smoke.swift -o "$contents/MacOS/Workngn"
codesign --force --sign - "$scratch/Workngn Next.app"
run() {
    env -i HOME="$home" CFFIXED_USER_HOME="$home" PATH=/usr/bin:/bin TMPDIR="$home/" \
        "$contents/MacOS/Workngn" "$home" "$1" || return $?
    test -f "$home/passed-$1"
    echo "Passed $1"
}
run create
run relaunch
run busy
if run crash; then exit 1; else test "$?" -eq 137; fi
test -f "$home/before-crash"
run recover
run cancel
cp ../../internal/providers/testdata/codex.sh "$home/mock"
chmod 700 "$home/mock"
run browser

# Keep the user's Git config, templates and working files outside the test.
repo="$home/Sample checkout"
mkdir "$repo" "$home/Not a checkout"
fixture_git() {
    env -i HOME="$home" PATH=/usr/bin:/bin GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null \
        /usr/bin/git -C "$repo" "$@"
}
fixture_git init -q -b main --template=
echo original > "$repo/note"
echo '.menu { overflow: hidden; }' > "$repo/layout.css"
fixture_git add note layout.css
fixture_git -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm Initial
echo staged > "$repo/note"
fixture_git add note
echo unstaged > "$repo/note"
echo keep > "$repo/extra"
echo '/* unstaged style */' > "$repo/layout.css"
before=$(fixture_git rev-parse HEAD)
run checkout
test "$(fixture_git symbolic-ref --short HEAD)" = main
test "$(fixture_git rev-parse HEAD)" = "$before"
test "$(fixture_git show :note)" = staged
test "$(cat "$repo/note")" = unstaged
test "$(cat "$repo/extra")" = keep
test ! -e "$repo/docs"
test "$(cat "$repo/layout.css")" = '/* unstaged style */'
test "$(fixture_git show :layout.css)" = '.menu { overflow: hidden; }'
branch=$(fixture_git for-each-ref --format='%(refname)' 'refs/heads/workngn/WNG-1-*')
fixture_git show "$branch:docs/tasks/WNG-1.md" | grep -q 'Local checkout test'

run owner
run gitcodex
test "$(fixture_git rev-parse HEAD)" = "$before"
test "$(fixture_git show :note)" = staged
test "$(cat "$repo/layout.css")" = '/* unstaged style */'
run backup
run restore
