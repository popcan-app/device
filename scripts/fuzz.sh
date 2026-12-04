#!/usr/bin/env bash
# Go native fuzzing (make fuzz). Failing inputs land in <package>/testdata/fuzz/<Target>/, where
# go test replays them on every run; commit them with the fix (docs/RULES.md TEST-6, TEST-7).
#
#   scripts/fuzz.sh list                          every package and fuzz target
#   scripts/fuzz.sh all [secs]                    every target for secs (default 60) each
#   scripts/fuzz.sh <package> <Target> [secs]     one target
#   scripts/fuzz.sh replay <package> <Target> <file>   run one saved input
set -euo pipefail
export LC_ALL=C
cd "$(git rev-parse --show-toplevel 2>/dev/null || dirname "$0")"

usage() {
  echo "usage: $0 list | all [secs] | <package> <Target> [secs] | replay <package> <Target> <file>" >&2
  exit 2
}

targets() {
  go list ./... | while read -r pkg; do
    go test -list '^Fuzz' "$pkg" | awk -v p="$pkg" '/^Fuzz/ { print p, $1 }'
  done
}

fuzz() {
  go test -run='^$' -fuzz="^$2\$" -fuzztime="${3}s" "$1"
}

case "${1:-}" in
  "") usage ;;
  list) targets ;;
  all)
    secs="${2:-60}"
    failed=0
    while read -r pkg target; do
      echo "== $pkg $target (${secs}s)" >&2
      fuzz "$pkg" "$target" "$secs" || failed=1
    done < <(targets)
    exit "$failed"
    ;;
  replay)
    [ $# -eq 4 ] || usage
    dir="$(go list -f '{{.Dir}}' "$2")/testdata/fuzz/$3"
    mkdir -p "$dir"
    name="$(basename "$4")"
    [ "$(cd "$(dirname "$4")" && pwd)" = "$dir" ] || cp "$4" "$dir/$name"
    go test -run="^$3/$name\$" "$2"
    ;;
  *)
    [ $# -ge 2 ] || usage
    fuzz "$1" "$2" "${3:-60}"
    ;;
esac
