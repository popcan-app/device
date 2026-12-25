#!/usr/bin/env bash
# image-changed.sh <commit>: prints "true" when HEAD needs an image built and booted, "false" when
# only documents changed since <commit>, the one the published image was built from. An empty or
# unknown commit, or one that isn't behind HEAD, means "true".
set -euo pipefail
base=${1:-}

document() {
  case $1 in
    docs/SOURCE.md) return 1 ;;
    docs/*.md | README.md | AGENTS.md | CLAUDE.md | CONTRIBUTING.md | CLA.md) return 0 ;;
    *) return 1 ;;
  esac
}

changed() {
  [[ $base =~ ^[0-9a-f]{40}$ ]] || return 0
  git merge-base --is-ancestor "$base" HEAD 2>/dev/null || return 0
  local files f
  files=$(git diff --name-only --no-renames "$base" HEAD) || return 0
  while IFS= read -r f; do
    [ -z "$f" ] || document "$f" || return 0
  done <<<"$files"
  return 1
}

if changed; then echo true; else echo false; fi
