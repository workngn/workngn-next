#!/bin/sh
# Local, headless smoke test. Builds but never runs the packaged application.
set -eu
umask 077
export GIT_NO_REPLACE_OBJECTS=1 GOPROXY=off GOENV=off GOWORK=off GOTOOLCHAIN=local
export LC_ALL=C COPYFILE_DISABLE=1
unset GOOS GOARCH GOFLAGS GOARM64 ZIPOPT
cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
rev=$(git rev-parse --verify 'HEAD^{commit}')
reject() {
    if tools/preview/mac.sh "$1" "$2" > "$work/log" 2>&1; then
        echo "Unexpectedly accepted $3" >&2
        exit 1
    fi
    grep -F "$3" "$work/log" >/dev/null
}
reject "$(git rev-parse --short HEAD)" "$work/no" "full commit"
mkdir "$work/exists"
reject "$rev" "$work/exists" "new output"
(GIT_INDEX_FILE="$work/empty-index" reject "$rev" "$work/no" "clean checkout")
test ! -e "$work/no"
tools/preview/mac.sh "$rev" "$work/first"
WORKNGN_DRAFT_VERIFY=1 tools/preview/mac.sh "$rev" "$work/second"
diff -r "$work/first" "$work/second"

# Check the second copy outside the repository with a digest from the first.
go build -trimpath -buildvcs=false -o "$work/verify-mac" ./tools/preview/verify-mac
folder="workngn-next-$(printf %.12s "$rev")-darwin-arm64-mac"
(
    cd "$work"
    digest=$(shasum -a 256 "first/$folder.zip")
    ./verify-mac "$rev" second "${digest%% *}"
    diff -r first second

    # Even with both checksum files updated, a changed signed resource must fail.
    ditto -x -k "second/$folder.zip" unpacked
    resource="Workngn Next.app/Contents/Resources/Team.html"
    (
        cd "unpacked/$folder"
        printf '\n<!-- changed -->\n' >> "$resource"
        line=$(shasum -a 256 "$resource")
        sed -i '' "s|^[0-9a-f]*  $resource$|$line|" SHA256SUMS
    )
    (cd unpacked && zip -q -X "../second/$folder.zip" "$folder/$resource" "$folder/SHA256SUMS")
    (cd second && shasum -a 256 "$folder.zip" manifest.json > SHA256SUMS)
    if ./verify-mac "$rev" second > log 2>&1; then
        echo "Accepted a changed signed resource" >&2
        exit 1
    fi
    grep -F "verify Workngn Next.app" log >/dev/null || { cat log >&2; exit 1; }
)
echo "Two identical local archives verified and a changed signed resource rejected"
