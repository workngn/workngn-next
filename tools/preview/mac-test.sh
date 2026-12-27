#!/bin/sh
# Local, headless smoke test. Builds but never runs the packaged application.
set -eu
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
tools/preview/mac.sh "$rev" "$work/second"
diff -r "$work/first" "$work/second"
echo "Two identical local archives verified"
