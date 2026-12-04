#!/bin/sh
# Builds a static overlay against /in/framework-res.apk and signs it into
# /out/system/product/overlay/<name>/: overlay.sh <manifest> <name> <res dir> [aapt2 link args].
set -eu
manifest=$1
name=$2
res=$3
shift 3
cd /w
[ -f k.jks ] || keytool -genkeypair -keystore k.jks -storepass popcan -keypass popcan -alias rro -dname CN=popcan-rro -keyalg RSA -validity 36500 >/dev/null
aapt2 compile --dir "$res" -o res.zip
aapt2 link -o unsigned.apk --manifest "$manifest" -I /in/framework-res.apk "$@" res.zip
mkdir -p "/out/system/product/overlay/$name"
apksigner sign --v4-signing-enabled false --ks k.jks --ks-pass pass:popcan --out "/out/system/product/overlay/$name/$name.apk" unsigned.apk
rm res.zip unsigned.apk
chmod 644 "/out/system/product/overlay/$name/$name.apk"
