#!/bin/sh
# A local Apple silicon archive. Never launch or install the payload here.
set -eu
umask 077
fail() { echo "$1" >&2; exit 1; }
[ "$#" -eq 2 ] || fail 'Usage: tools/preview/mac.sh FULL_COMMIT NEW_OUTPUT_DIRECTORY'
[ "$(uname -sm)" = 'Darwin arm64' ] || fail 'Requires native macOS on Apple silicon.'
case "$2" in
    /*) out=$2 ;;
    *) out=$PWD/$2 ;;
esac
[ ! -e "$out" ] && [ ! -L "$out" ] || fail 'Choose a new output directory.'
cd "$(dirname "$0")/../.."
export GIT_NO_REPLACE_OBJECTS=1 GOPROXY=off GOENV=off GOWORK=off GOTOOLCHAIN=local
export LC_ALL=C TZ=UTC COPYFILE_DISABLE=1
unset GOOS GOARCH GOFLAGS GOARM64 ZIPOPT
rev=$(git rev-parse --verify 'HEAD^{commit}')
[ "$1" = "$rev" ] || fail 'Expected the full commit ID of HEAD.'
status=$(git status --porcelain=v1 --untracked-files=all)
[ -z "$status" ] || fail 'Build from a clean checkout.'
[ "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" = darwin/arm64 ] || fail 'Use native Go for darwin/arm64.'

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
work=$(cd "$work" && pwd -P)
mkdir "$work/src" "$work/stage" "$work/checked"
git archive --format=tar -o "$work/source.tar" "$rev"
tar -xf "$work/source.tar" -C "$work/src"
cmp tools/preview/mac.sh "$work/src/tools/preview/mac.sh"
(
    cd "$work/src"
    go build -trimpath -buildvcs=false -o "$work/preview" ./tools/preview
)
# The CLI builder exports HEAD itself. Fail if it saw another revision.
GOROOT="$(go env GOROOT)" "$work/preview" -target darwin/arm64 -out "$work/cli"
(cd "$work/cli" && shasum -a 256 -c SHA256SUMS)
cli="$work/cli/manifest.json"
[ "$(plutil -extract applicationCommit raw "$cli")" = "$rev" ] || fail 'Source revision changed.'
prefix="workngn-next-$(printf %.12s "$rev")-darwin-arm64"
tar -xzf "$work/cli/$prefix.tar.gz" -C "$work/stage"
folder="$prefix-mac"
mv "$work/stage/$prefix" "$work/stage/$folder"
dest="$work/stage/$folder"
"$work/src/desktop/macos/build.sh" "$dest"

# Use an explicit list. Do not ship build directories, local metadata or logs.
app='Workngn Next.app'
contents="$app/Contents"
set -- workngn-next workngn-handoff workngn-publish LICENSE QUICKSTART.md \
    "$contents/Info.plist" "$contents/MacOS/Workngn" "$contents/Helpers/workngn" "$contents/Helpers/workngn-publish" \
    "$contents/Helpers/workngn-team-bridge" "$contents/Resources/Team.html" \
    "$contents/Resources/Workngn.icns" "$contents/Resources/LICENSE" "$contents/_CodeSignature/CodeResources"
(
    cd "$dest"
    swift=$(xcrun swiftc --version 2>/dev/null)
    sdk=$(xcrun --sdk macosx --show-sdk-version)
    plutil -create xml1 manifest.json
    plutil -insert applicationCommit -string "$rev" manifest.json
    plutil -insert target -string darwin/arm64 manifest.json
    plutil -insert goVersion -string "$(plutil -extract goVersion raw "$cli")" manifest.json
    plutil -insert swiftVersion -string "$swift" manifest.json
    plutil -insert macOSSDK -string "$sdk" manifest.json
    plutil -insert signing -string 'local ad hoc' manifest.json
    plutil -insert notarized -bool NO manifest.json
    plutil -convert json manifest.json
    shasum -a 256 "$@" manifest.json > SHA256SUMS
    for file in "$@" manifest.json SHA256SUMS; do
        [ -f "$file" ] && [ ! -L "$file" ] || fail 'Expected a regular file.'
        touch -t 200001010000 "$file"
        printf '%s/%s\n' "$folder" "$file"
    done > "$work/files"
)
archive="$folder.zip"
(cd "$work/stage" && zip -q -X "$work/$archive" -@ < "$work/files")
ditto -x -k "$work/$archive" "$work/checked"
(
    cd "$work/checked/$folder"
    cmp manifest.json "$dest/manifest.json"
    cmp SHA256SUMS "$dest/SHA256SUMS"
    shasum -a 256 -c SHA256SUMS
    for binary in workngn-next workngn-handoff workngn-publish "$contents/MacOS/Workngn" "$contents/Helpers/workngn" "$contents/Helpers/workngn-publish" "$contents/Helpers/workngn-team-bridge"; do
        [ -x "$binary" ] && [ "$(lipo -archs "$binary")" = arm64 ] || fail 'Expected an executable for arm64.'
    done
    codesign --verify --strict "$contents/Helpers/workngn"
    codesign --verify --strict "$contents/Helpers/workngn-publish"
    codesign --verify --strict "$contents/Helpers/workngn-team-bridge"
    codesign --verify --deep --strict "$app"
)
cp "$dest/manifest.json" "$work/manifest.json"
(cd "$work" && shasum -a 256 "$archive" manifest.json > SHA256SUMS)
mkdir "$out"
cp "$work/$archive" "$work/manifest.json" "$work/SHA256SUMS" "$out/"
(cd "$out" && shasum -a 256 -c SHA256SUMS)
echo "Verified local preview $archive"
