#!/usr/bin/env bash
# Every integration test runs in exactly one part, and CI runs every part.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() { echo "it-shard_test: $*" >&2; exit 1; }

all=$(sed -nE 's/^func (Test[A-Za-z0-9_]+)\(.*/\1/p' it/*_test.go | grep -vx TestMain | sort)
[ -n "$all" ] || fail "no tests"
ran=
for part in $(bash scripts/it-shard.sh list); do
  args=$(bash scripts/it-shard.sh args "$part")
  read -r flag pattern <<<"$args"
  case $flag in
    -test.run) got=$(grep -xE "$pattern" <<<"$all") ;;
    -test.skip) got=$(grep -vxE "$pattern" <<<"$all") ;;
    *) fail "$part: $args" ;;
  esac
  [ -n "$got" ] || fail "$part runs nothing"
  ran+=$got$'\n'
  for f in $(bash scripts/it-shard.sh files "$part"); do
    if grep -E 'phase\(t, "[a-z]+"\)' "it/${f}_test.go"; then fail "it/${f}_test.go has a test of a later phase, which only rest runs"; fi
  done
done
[ "$(sed '/^$/d' <<<"$ran" | sort)" = "$all" ] || fail "a test runs in no part or in two"

if bash scripts/it-shard.sh args nothing 2>/dev/null; then fail "an unknown part is accepted"; fi

want="        part: [$(bash scripts/it-shard.sh list | paste -sd , - | sed 's/,/, /g')]"
grep -qxF "$want" .github/workflows/release.yml || fail "release.yml doesn't run the parts: $want"
echo "it-shard_test: $(wc -l <<<"$all" | tr -d ' ') tests, each in one part"
