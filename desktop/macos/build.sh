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
    export CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local
    go build -trimpath -buildvcs=false -o "$scratch/workngn-team-bridge" ./cmd/workngn-team-bridge
    "$scratch/workngn-team-bridge" -bundle > "$contents/Resources/Team.html"
    mv "$scratch/workngn-team-bridge" "$contents/Helpers/workngn-team-bridge"
    tags=""
    if [ "${WORKNGN_DRAFT_VERIFY:-0}" = 1 ]; then
        export CGO_ENABLED=1
        tags=workngn_draft
    fi
    go build -tags "$tags" -trimpath -buildvcs=false -o "$contents/Helpers/workngn" .
    go build -tags "$tags" -trimpath -buildvcs=false -o "$contents/Helpers/workngn-publish" ./cmd/workngn-publish
)
xcrun swiftc -target "$(uname -m)-apple-macosx13.0" -O -swift-version 5 \
    App.swift Recovery.swift TeamWindow.swift CodexExecutable.swift Backup.swift Checkout.swift DraftBridge.swift Origin.swift Draft.swift DraftChannel.swift Owner.swift Handoff.swift TicketCopy.swift GitCodex.swift SessionLimit.swift Launcher.swift -o "$contents/MacOS/Workngn"
codesign --force --sign - -i ai.workngn.next.preview.workspace "$contents/Helpers/workngn"
codesign --force --sign - -i ai.workngn.next.preview.publisher "$contents/Helpers/workngn-publish"
codesign --force --sign - "$contents/Helpers/workngn-team-bridge"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
