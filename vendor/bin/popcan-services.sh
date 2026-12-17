#!/system/bin/sh
files=/data/user_de/0/app.popcan.device/files
if [ -f "$files/signatures/enabled" ]; then
  setprop ro.popcan.signatures 1
  log -t popcan-services "signature override on for this boot"
fi
for s in microg store; do
  grep -qx "$s=1" "$files/services/word" 2>/dev/null || continue
  setprop "ro.popcan.services.$s" 1
  log -t popcan-services "$s on for this boot"
done
