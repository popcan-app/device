#!/bin/sh
set -eu
case "$TARGETARCH" in
  arm64) isa=arm64 ;;
  amd64) isa=x86_64 ;;
  *) echo "dexopt: unsupported TARGETARCH $TARGETARCH" >&2; exit 1 ;;
esac

mkdir -p /chroot/apex /chroot/tmp /out/system
for apex in /chroot/system/apex/*.apex; do
  [ -f "$apex" ] || continue
  name=$(basename "$apex" .apex)
  unzip -q "$apex" apex_payload.img -d /tmp
  mkdir -p "/chroot/apex/$name"
  debugfs -R "rdump / /chroot/apex/$name" /tmp/apex_payload.img >/dev/null 2>&1
  rm -f /tmp/apex_payload.img
done

ln -sfn /chroot/system /system
ln -sfn /chroot/system/system_ext /system_ext
ln -sfn /chroot/apex /apex

export ANDROID_ROOT=/system
export ANDROID_DATA=/chroot/tmp
export LD_LIBRARY_PATH="/apex/com.android.runtime/lib64:/apex/com.android.runtime/lib64/bionic:/apex/com.android.art/lib64:/apex/com.android.i18n/lib64:/apex/com.android.os.statsd/lib64:/apex/com.android.conscrypt/lib64:/system/lib64"

/apex/com.android.art/bin/oatdump --header-only --oat-file="/stock-fw/$isa/boot.oat" > /tmp/bhdr.txt 2>/dev/null
/apex/com.android.art/bin/oatdump --header-only --oat-file="/stock-fw/oat/$isa/telecom.odex" > /tmp/thdr.txt 2>/dev/null
feats=$(awk '/^INSTRUCTION SET FEATURES:$/{getline; print; exit}' /tmp/thdr.txt)
apexv=$(sed -n 's/^apex-versions = //p' /tmp/thdr.txt | head -1)
bcp_primary=$(sed -n 's/^bootclasspath = //p' /tmp/bhdr.txt | head -1)
bcp_full=$(sed -n 's/^bootclasspath = //p' /tmp/thdr.txt | head -1)
bcp_ext=${bcp_full#"${bcp_primary}":}
rm -rf /stock-fw /tmp/bhdr.txt /tmp/thdr.txt
[ -n "$feats" ] && [ -n "$apexv" ] && [ -n "$bcp_primary" ] && [ -n "$bcp_full" ] && [ "$bcp_ext" != "$bcp_full" ]

# One thread each (-j1): with more, the .vdex files differ from build to build and so do the layers they are in.
mkdir -p "/system/framework/$isa" "/out/system/framework/$isa"

set --
OLDIFS=$IFS; IFS=:
for j in $bcp_primary; do set -- "$@" "--dex-file=$j" "--dex-location=$j"; done
IFS=$OLDIFS
/apex/com.android.art/bin/dex2oat64 \
  -j1 \
  --runtime-arg -Xuse-stderr-logger \
  --runtime-arg -Xgc:CC \
  --android-root=/system \
  --runtime-arg -Xbootclasspath:"$bcp_primary" \
  --runtime-arg -Xbootclasspath-locations:"$bcp_primary" \
  --base=0x70000000 \
  "$@" \
  --oat-file="/system/framework/$isa/boot.oat" \
  --oat-location="/system/framework/$isa/boot.oat" \
  --image="/system/framework/$isa/boot.art" \
  --multi-image \
  --image-format=lz4 \
  --compiler-filter=speed-profile \
  --profile-file=/apex/com.android.art/etc/boot-image.prof \
  --profile-file=/system/etc/boot-image.prof \
  --dirty-image-objects=/apex/com.android.art/etc/dirty-image-objects \
  --dirty-image-objects=/system/etc/dirty-image-objects \
  --apex-versions="$apexv" \
  --avoid-storing-invocation \
  --compilation-reason=prebuilt \
  --instruction-set="$isa" \
  --instruction-set-features="$feats"

set --
OLDIFS=$IFS; IFS=:
for j in $bcp_ext; do set -- "$@" "--dex-file=$j" "--dex-location=$j"; done
IFS=$OLDIFS
/apex/com.android.art/bin/dex2oat64 \
  -j1 \
  --runtime-arg -Xuse-stderr-logger \
  --runtime-arg -Xgc:CC \
  --android-root=/system \
  --boot-image=/system/framework/boot.art \
  --runtime-arg -Xbootclasspath:"$bcp_full" \
  --runtime-arg -Xbootclasspath-locations:"$bcp_full" \
  "$@" \
  --oat-file="/system/framework/$isa/boot.oat" \
  --oat-location="/system/framework/$isa/boot.oat" \
  --output-vdex="/system/framework/$isa/boot-framework-adservices.vdex" \
  --image="/system/framework/$isa/boot.art" \
  --single-image \
  --image-format=lz4 \
  --compiler-filter=verify \
  --apex-versions="$apexv" \
  --avoid-storing-invocation \
  --compilation-reason=prebuilt \
  --instruction-set="$isa" \
  --instruction-set-features="$feats"

for f in /system/framework/"$isa"/boot*.vdex; do
  base=$(basename "$f")
  mv "$f" "/system/framework/$base"
  ln -s "../$base" "$f"
  cp "/system/framework/$base" "/out/system/framework/$base"
  ln -s "../$base" "/out/system/framework/$isa/$base"
done
cp /system/framework/"$isa"/boot*.art /system/framework/"$isa"/boot*.oat "/out/system/framework/$isa/"

for boot_oat in "/system/framework/$isa/boot.oat" "/system/framework/$isa/boot-framework-adservices.oat"; do
  /apex/com.android.art/bin/oatdump --header-only --oat-file="$boot_oat" > /tmp/verify.txt 2>/dev/null
  grep -qx "concurrent-copying = true" /tmp/verify.txt
  rm -f /tmp/verify.txt
done

compile() {
  dex=$1
  rel=$2
  clc=$3
  filter=$4
  check=$(mktemp)
  out_dir="/out/system/${rel%/*}"
  mkdir -p "/system/${rel%/*}" "$out_dir"
  /apex/com.android.art/bin/dex2oat64 \
    -j1 \
    --runtime-arg -Xuse-stderr-logger \
    --runtime-arg -Xgc:CC \
    --android-root=/system \
    --dex-file="$dex" \
    --dex-location="$dex" \
    --oat-file="/system/${rel}.odex" \
    --output-vdex="/system/${rel}.vdex" \
    --boot-image=/system/framework/boot.art:/system/framework/boot-framework-adservices.art \
    --runtime-arg -Xbootclasspath:"$bcp_full" \
    --runtime-arg -Xbootclasspath-locations:"$bcp_full" \
    --class-loader-context="$clc" \
    --apex-versions="$apexv" \
    --avoid-storing-invocation \
    --compilation-reason=prebuilt \
    --instruction-set="$isa" \
    --instruction-set-features="$feats" \
    --compiler-filter="$filter"
  /apex/com.android.art/bin/oatdump --header-only --oat-file="/system/${rel}.odex" > "$check" 2>/dev/null
  grep -qx "concurrent-copying = true" "$check"
  if grep -qE '^classpath = .*\{.*PCL\[\]' "$check"; then echo "dexopt: $rel: a shared library is missing from $clc" >&2; exit 1; fi
  grep -qxE "bootclasspath-checksums = i;[0-9]+/[0-9a-f]+:i;[0-9]+/[0-9a-f]+" "$check"
  rm -f "$check"
  cp "/system/${rel}.odex" "/system/${rel}.vdex" "$out_dir/"
}

compile /system/framework/services.jar "framework/oat/$isa/services" 'PCL[/system/framework/com.android.location.provider.jar]' speed &
services=$!
compile /system/priv-app/PopcanDevice/PopcanDevice.apk "priv-app/PopcanDevice/oat/$isa/PopcanDevice" 'PCL[]' speed
compile /system/app/PopcanPrint/PopcanPrint.apk "app/PopcanPrint/oat/$isa/PopcanPrint" 'PCL[]' speed
compile /system/priv-app/ContactsProvider/ContactsProvider.apk "priv-app/ContactsProvider/oat/$isa/ContactsProvider" 'PCL[]' verify
compile /system/priv-app/DownloadProvider/DownloadProvider.apk "priv-app/DownloadProvider/oat/$isa/DownloadProvider" 'PCL[]' verify
compile /system/priv-app/CalendarProvider/CalendarProvider.apk "priv-app/CalendarProvider/oat/$isa/CalendarProvider" 'PCL[]' verify
compile /system/product/app/webview/webview.apk "product/app/webview/oat/$isa/webview" 'PCL[]' verify
compile /system/product/app/Chromium/Chromium.apk "product/app/Chromium/oat/$isa/Chromium" 'PCL[]' verify

window='PCL[/system_ext/framework/androidx.window.extensions.jar]#PCL[/system_ext/framework/androidx.window.sidecar.jar]'
compile /system/priv-app/GmsCore/GmsCore.apk "priv-app/GmsCore/oat/$isa/GmsCore" "PCL[]{PCL[/system/framework/android.test.base.jar]#PCL[/system/framework/com.android.location.provider.jar]#PCL[/system/framework/org.apache.http.legacy.jar]#$window}" verify
compile /system/priv-app/FakeStore/FakeStore.apk "priv-app/FakeStore/oat/$isa/FakeStore" "PCL[]{PCL[/system/framework/android.test.base.jar]#$window}" verify
compile /system/priv-app/PopcanStore/PopcanStore.apk "priv-app/PopcanStore/oat/$isa/PopcanStore" 'PCL[]' speed

wait "$services"

find /out -type d -exec chmod 755 {} +
find /out -type f -exec chmod 644 {} +
rm -rf /system /system_ext /apex /chroot
