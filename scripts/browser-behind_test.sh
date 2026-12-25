#!/usr/bin/env bash
# Tests browser-behind.sh with a stand-in for gh.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "browser-behind: $*" >&2; exit 1; }

mkdir -p "$tmp/bin" "$tmp/scripts" "$tmp/versions"
cp "$here/browser-behind.sh" "$tmp/scripts/"
sed 's/^  release: v.*/  release: v1.9.0/' "$here/../versions/16.yaml" > "$tmp/versions/16.yaml"
printf '#!/bin/sh\n[ "$1 $2 $3 $4" = "release view --repo popcan-app/browser" ] || exit 9\necho "$NEWEST"\n' > "$tmp/bin/gh"
chmod +x "$tmp/bin/gh"
run() { NEWEST=$1 GITHUB_ACTIONS=true PATH="$tmp/bin:$PATH" bash "$tmp/scripts/browser-behind.sh" 2>&1; }

run v1.9.0 >/dev/null || fail "warned about the newest release"
if out=$(run v1.10.0); then fail "said nothing about a newer release"; fi
grep -q '^::warning .*v1\.9\.0.*v1\.10\.0' <<<"$out" || fail "the warning does not name both releases"
code=0; run '' >/dev/null || code=$?
[ "$code" = 2 ] || fail "took no answer for an old or a current browser"
echo "browser-behind: ok"
