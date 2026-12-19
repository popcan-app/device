#!/bin/sh
# Appends the low-memory killer's settings to the vendor build.prop: lmkd.sh <lmkd.prop> <vendor build.prop> <system build.prop>.
set -eu
props=$1 vendor=$2 system=$3
if grep -q '^ro\.lmk\.' "$vendor" "$system"; then exit 1; fi
if grep -qv '^ro\.lmk\.[a-z_]*=[a-z0-9]*$' "$props"; then exit 1; fi
cat "$props" >> "$vendor"
grep -qx 'ro.lmk.lowmem_min_oom_score=1001' "$vendor"
