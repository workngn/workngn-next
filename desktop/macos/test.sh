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
xcrun swiftc -swift-version 5 Origin.swift Owner.swift Tests/OriginTests.swift -o "$scratch/check"
"$scratch/check"
./build.sh "$scratch"
contents="$scratch/Workngn Next.app/Contents"
xcrun swiftc -swift-version 5 Backup.swift Tests/BackupTests.swift -o "$scratch/backup-check"
(cd ../.. && go test -count=1 -run '^TestDesktopBackup$' . -args \
    -desktop-helper "$contents/Helpers/workngn" -desktop-backup-test "$scratch/backup-check")
if [ "${1:-}" = "--headless" ]; then
    # Compile the desktop test entry point without starting AppKit or WebKit.
    xcrun swiftc -swift-version 5 App.swift Backup.swift Origin.swift Owner.swift Tests/Smoke.swift -o "$scratch/smoke"
    cd ../..
    go test -count=1 -run '^TestDesktopLifecycle$' . -args -desktop-helper "$contents/Helpers/workngn"
    exit
fi
home="$scratch/disposable"
mkdir "$home"
touch "$home/qa-only"
plutil -replace CFBundleIdentifier -string ai.workngn.next.preview.tests "$contents/Info.plist"
xcrun swiftc -swift-version 5 App.swift Backup.swift Origin.swift Owner.swift Tests/Smoke.swift -o "$contents/MacOS/Workngn"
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
run owner
run backup
run restore
