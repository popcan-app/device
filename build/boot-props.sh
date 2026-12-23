#!/bin/sh
# Boot-time properties added to the vendor build.prop: boot-props.sh <vendor build.prop> <system build.prop>.
set -eu
sdk=$(sed -n 's/^ro\.build\.version\.sdk=\([0-9]*\)$/\1/p' "$2")
[ -n "$sdk" ]
if grep -q -e '^pm.dexopt.first-boot=' -e '^pm.dexopt.disable_bg_dexopt=' -e '^ro.hw_timeout_multiplier=' -e '^ro.hardware.hwcomposer=' "$1"; then exit 1; fi
[ "$sdk" -lt 31 ] || echo 'pm.dexopt.first-boot=skip' >> "$1"
echo 'pm.dexopt.disable_bg_dexopt=true' >> "$1"
echo 'ro.hw_timeout_multiplier=3' >> "$1"
printf 'ro.hardware.hwcomposer=popcan\nfw.max_users=1000\ndebug.sf.nobootanimation=1\nro.popcan.headless=1\n' >> "$1"
