#!/system/bin/sh
flag=/data/user_de/0/app.popcan.device/files/signatures/enabled
[ -f "$flag" ] || exit 0
setprop ro.popcan.signatures 1
log -t popcan-services "signature override on for this boot"
