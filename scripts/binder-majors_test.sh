#!/usr/bin/env bash
# Tests binder-majors.sh and the device rules boot.sh makes of it, with a stand-in for docker.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "binder-majors: $*" >&2; exit 1; }

majors() {
  printf 'Character devices:\n  1 mem\n%b\nBlock devices:\n  7 loop\n' "$1" > "$tmp/devices"
  sh "$here/binder-majors.sh" "$tmp/devices" 2>/dev/null | paste -sd ' ' -
}
[ "$(majors '510 binder')" = 510 ] || fail "missed the C driver"
[ "$(majors '509 rust_binder')" = 509 ] || fail "missed the Rust driver"
[ "$(majors '510 binder\n509 rust_binder')" = "510 509" ] || fail "missed one of two drivers"
if majors '510 hwbinder\n511 binder_other' >/dev/null; then fail "took another device for binder"; fi

mkdir -p "$tmp/scripts" "$tmp/bin"
cp "$here/boot.sh" "$tmp/scripts/"
printf '#!/bin/sh\nprintf "510\\n509\\n"\n' > "$tmp/scripts/binder-majors.sh"
printf '#!/bin/sh\n[ "$1" != create ] || printf "%%s\\n" "$@" > "%s/args"\n' "$tmp" > "$tmp/bin/docker"
chmod +x "$tmp/bin/docker"
PATH="$tmp/bin:$PATH" ADB_KEY='' ADB_PORT='' bash "$tmp/scripts/boot.sh" >/dev/null || fail "boot.sh failed"
for major in 510 509; do
  grep -qx "c $major:\* rwm" "$tmp/args" || fail "boot.sh gives the phone no rule for major $major"
done
echo "binder-majors: ok"
