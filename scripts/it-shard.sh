#!/usr/bin/env bash
# The parts CI divides the integration suite into, each on a runner of its own.
# list: their names, one per line. files <part>: the test files a part names.
# args <part>: its go test flags. "rest" is everything no other part names, so a new test
# always runs, and it alone runs the phases after a restart.
set -euo pipefail
cd "$(dirname "$0")/.."

files() {
  case $1 in
    pages) echo scroll ui_place ui_watch ui_silent ui_unanswered anr ;;
    touch) echo input ui_wait device typing displays keyframe camera audio ;;
    browser) echo chromium browser_fixed sessions reading_off agents agents_owner dns net routes clone_routes ;;
    print) echo print print_page downloads ;;
    print_hang) echo print_hang ;;
    rest) ;;
    *) echo "it-shard: no part $1" >&2; return 2 ;;
  esac
}

names() {
  local f found
  for f in "$@"; do
    found=$(sed -nE 's/^func (Test[A-Za-z0-9_]+)\(t \*testing\.T\).*/\1/p' "it/${f}_test.go")
    [ -n "$found" ] || { echo "it-shard: no tests in it/${f}_test.go" >&2; return 1; }
    printf '%s\n' "$found"
  done
}

args() {
  local flag=-test.run part=$1 picked tests
  picked=$(files "$part")
  if [ "$part" = rest ]; then
    flag=-test.skip
    picked="$(files pages) $(files touch) $(files browser) $(files print) $(files print_hang)"
  fi
  # shellcheck disable=SC2086
  tests=$(names $picked)
  printf '%s ^(%s)$\n' "$flag" "$(paste -sd '|' - <<<"$tests")"
}

case ${1:-} in
  list) printf '%s\n' pages touch browser print print_hang rest ;;
  files) files "${2:?}" ;;
  args) args "${2:?}" ;;
  *) echo "usage: $0 list|files <part>|args <part>" >&2; exit 2 ;;
esac
