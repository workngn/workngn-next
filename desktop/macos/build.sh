#!/bin/sh
set -eu
if [ "$#" -ne 1 ] || [ ! -d "$1" ]; then
    echo 'Usage: desktop/macos/build.sh EXISTING_OUTPUT_DIRECTORY' >&2
    exit 2
fi
out=$(cd "$1" && pwd -P)
cd "$(dirname "$0")"
app="$out/Workngn Next.app"
mkdir "$app"
contents="$app/Contents"
mkdir -p "$contents/MacOS" "$contents/Helpers" "$contents/Resources"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
mkdir "$scratch/Workngn.iconset"
xcrun swift Icon.swift "$scratch/Workngn.iconset"
iconutil -c icns "$scratch/Workngn.iconset" -o "$contents/Resources/Workngn.icns"
cp ../../LICENSE "$contents/Resources/"
cp Info.plist "$contents/"
(
    cd ../..
    CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go build -trimpath -buildvcs=false -o "$contents/Helpers/workngn" .
    CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local go build -trimpath -buildvcs=false -o "$contents/Helpers/workngn-publish" ./cmd/workngn-publish
)
xcrun swiftc -target "$(uname -m)-apple-macosx13.0" -O -swift-version 5 \
    App.swift CodexExecutable.swift Backup.swift Checkout.swift Draft.swift DraftBridge.swift Origin.swift Owner.swift Handoff.swift GitCodex.swift SessionLimit.swift Launcher.swift -o "$contents/MacOS/Workngn"
codesign --force --sign - "$contents/Helpers/workngn"
codesign --force --sign - "$contents/Helpers/workngn-publish"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
