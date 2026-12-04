#!/bin/sh
# Limits wpa_supplicant's own scans to the channel of popcan-wifi.sh's
# access point: freq-list.sh <popcan-wifi.sh> <wpa_supplicant.conf>.
set -eu
ch=$(sed -n 's/.*\\nchannel=\([0-9][0-9]*\)\\n.*/\1/p' "$1")
[ -n "$ch" ]
[ "$ch" -ge 1 ]
[ "$ch" -le 13 ]
grep -qx 'ap_scan=1' "$2"
if grep -q '^freq_list=' "$2"; then exit 1; fi
echo "freq_list=$((2407 + 5 * ch))" >> "$2"
