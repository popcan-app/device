#!/bin/sh
# Preloads libpopcan_selinux.so into servicemanager, after the LD_PRELOAD
# that init may export to every service (popcan-ashmem.rc).
set -eu
rc=/in/system/etc/init/servicemanager.rc
grep -q 'selinux_status_updated' /in/servicemanager
[ "$(od -An -tx1 -j4 -N1 /in/servicemanager | tr -d ' ')" = 02 ]
grep -qx 'service servicemanager /system/bin/servicemanager' "$rc"
if grep -q 'LD_PRELOAD' "$rc"; then exit 1; fi
cat /in/system/etc/init/*.rc | sed -n 's/^ *export LD_PRELOAD \(.*\)$/\1/p' > /tmp/pre
[ "$(wc -l < /tmp/pre)" -le 1 ]
pre=$(cat /tmp/pre)
mkdir -p /out/system/etc/init
awk -v l="    setenv LD_PRELOAD ${pre:+$pre:}/system/lib64/libpopcan_selinux.so" '{ print } /^service servicemanager / { print l }' "$rc" > /out/system/etc/init/servicemanager.rc
[ "$(grep -c '^    setenv LD_PRELOAD .*/system/lib64/libpopcan_selinux.so$' /out/system/etc/init/servicemanager.rc)" = 1 ]
chmod 644 /out/system/etc/init/servicemanager.rc
