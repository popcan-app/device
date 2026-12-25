#!/usr/bin/env bash
# Fails when versions/16.yaml pins another release of the browser than the newest one.
set -euo pipefail
repo=popcan-app/browser
pinned=$(sed -n '/^chromium:$/,/^$/s/^  release: //p' "$(dirname "$0")/../versions/16.yaml")
[ -n "$pinned" ] || { echo "browser-behind: no chromium.release in versions/16.yaml" >&2; exit 2; }
newest=$(gh release view --repo "$repo" --json tagName -q .tagName) && [ -n "$newest" ] ||
  { echo "browser-behind: can't read the newest release of $repo" >&2; exit 2; }
if [ "$pinned" != "$newest" ]; then
  message="the image has $repo $pinned, the newest release is $newest: run scripts/bump-browser.sh"
  [ -z "${GITHUB_ACTIONS:-}" ] || echo "::warning title=Browser behind::$message"
  echo "browser-behind: $message" >&2
  exit 1
fi
echo "browser-behind: $pinned is the newest release"
