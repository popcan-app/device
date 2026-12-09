#!/usr/bin/env bash
# Reference copy: consumers copy this file to scripts/translations.sh and set target and dest.
set -euo pipefail

target="${TRANSLATIONS_TARGET:-ts}"
dest="${TRANSLATIONS_DEST:-vendor/translations}"
version="$dest/TRANSLATIONS_VERSION"

tree_hash() {
  (cd "$dest" && find . -type f ! -name TRANSLATIONS_VERSION -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256) | shasum -a 256 | cut -d' ' -f1
}

pinned() {
  sed -n 's/^commit //p' "$version"
}

case "${1:-}" in
vendor)
  src="${2:-../translations}"
  ref="${TRANSLATIONS_REF:-HEAD}"
  commit="$(git -C "$src" rev-parse --verify "$ref^{commit}")"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  git -C "$src" archive "$commit" "gen/$target" | tar -x -C "$tmp"
  rm -rf "$dest"
  mkdir -p "$dest"
  cp -R "$tmp/gen/$target/." "$dest/"
  printf 'commit %s\ntarget %s\ntree %s\n' "$commit" "$target" "$(tree_hash)" > "$version"
  echo "vendored translations gen/$target at $commit into $dest"
  ;;
check)
  if [ ! -f "$version" ]; then
    echo "$version is missing; run scripts/translations.sh vendor" >&2
    exit 1
  fi
  want="$(sed -n 's/^tree //p' "$version")"
  got="$(tree_hash)"
  if [ "$want" != "$got" ]; then
    echo "$dest differs from $version (want $want, got $got); vendored files are never edited by hand" >&2
    exit 1
  fi
  if [ "$(sed -n 's/^target //p' "$version")" != "$target" ]; then
    echo "$version was vendored from another target" >&2
    exit 1
  fi
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1 && [ -n "$(git ls-files --others --exclude-standard -- "$dest")" ]; then
    echo "$dest has untracked files" >&2
    exit 1
  fi
  ;;
drift)
  src="${2:-../translations}"
  ref="${TRANSLATIONS_REF:-HEAD}"
  head="$(git -C "$src" rev-parse --verify "$ref^{commit}")"
  pin="$(pinned)"
  if ! git -C "$src" cat-file -e "$pin^{commit}" 2>/dev/null; then
    echo "pinned commit $pin is not in $src; fetch it" >&2
    exit 1
  fi
  if git -C "$src" diff --quiet "$pin" "$head" -- "gen/$target"; then
    echo "translations gen/$target: up to date with $head"
  else
    echo "translations gen/$target changed between $pin and $head:" >&2
    git -C "$src" diff --stat "$pin" "$head" -- "gen/$target" >&2
    echo "run scripts/translations.sh vendor" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: scripts/translations.sh vendor [translations-dir] | check | drift [translations-dir]" >&2
  exit 2
  ;;
esac
