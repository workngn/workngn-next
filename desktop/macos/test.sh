#!/bin/sh
set -eu
cd "$(dirname "$0")"
scratch=$(mktemp -d)
scratch=$(cd "$scratch" && pwd -P)
trap 'rm -rf "$scratch"' EXIT
xcrun swiftc -swift-version 5 Origin.swift Tests/OriginTests.swift -o "$scratch/check"
"$scratch/check"
./build.sh "$scratch"
contents="$scratch/Workngn Next.app/Contents"
home="$scratch/disposable"
mkdir "$home"
touch "$home/qa-only"
plutil -replace CFBundleIdentifier -string ai.workngn.next.preview.tests "$contents/Info.plist"
xcrun swiftc -swift-version 5 App.swift Origin.swift Tests/Smoke.swift -o "$contents/MacOS/Workngn"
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
