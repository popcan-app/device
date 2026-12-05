#!/system/bin/sh
# Binds the services.jar with the signature override over the stock one for
# this boot when the system app turned the override on, before zygote starts.
flag=/data/user_de/0/app.popcan.device/files/signatures/enabled
jar=/system/framework/popcan/services.jar
[ -f "$flag" ] || exit 0
[ -f "$jar" ] || exit 0
mount --bind "$jar" /system/framework/services.jar || exit 1
log -t popcan-signatures "signature override on for this boot"
