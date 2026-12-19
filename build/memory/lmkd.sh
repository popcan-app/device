#!/bin/sh
# Appends the low-memory killer's settings to the vendor build.prop:
# lmkd.sh <lmkd.prop> <vendor build.prop> <every other build.prop the image ships>...
set -eu
props=$1 vendor=$2
shift 2
if grep -q '^ro\.lmk\.' "$vendor" "$@"; then exit 1; fi
if grep -qv '^ro\.lmk\.[a-z_]*=[a-z0-9]*$' "$props"; then exit 1; fi
cat "$props" >> "$vendor"
grep -qx 'ro.lmk.lowmem_min_oom_score=1001' "$vendor"
