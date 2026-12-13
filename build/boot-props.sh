#!/bin/sh
# Boot-time properties added to the vendor build.prop: boot-props.sh <vendor build.prop> <system build.prop>.
set -eu
sdk=$(sed -n 's/^ro\.build\.version\.sdk=\([0-9]*\)$/\1/p' "$2")
[ -n "$sdk" ]
if grep -q -e '^pm.dexopt.first-boot=' -e '^ro.hw_timeout_multiplier=' "$1"; then exit 1; fi
[ "$sdk" -lt 31 ] || echo 'pm.dexopt.first-boot=skip' >> "$1"
echo 'ro.hw_timeout_multiplier=3' >> "$1"
