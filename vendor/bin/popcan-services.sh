#!/system/bin/sh
# Binds Popcan's services.jar over the stock one before zygote starts: touches are
# never dropped as untrusted on any boot, and the signature override works only on
# boots where the system app turned it on.
flag=/data/user_de/0/app.popcan.device/files/signatures/enabled
jar=/system/framework/popcan/services.jar
[ -f "$jar" ] || exit 0
mount --bind "$jar" /system/framework/services.jar || exit 1
[ -f "$flag" ] || exit 0
setprop ro.popcan.signatures 1
log -t popcan-services "signature override on for this boot"
