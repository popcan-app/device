#!/bin/sh
# Tests split.sh on a small tree; needs GNU find, so it runs on Linux only.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
if ! find --version >/dev/null 2>&1 || ! touch --version >/dev/null 2>&1; then
  echo "build/layers: ok (Linux only)"
  exit 0
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "build/layers: $*" >&2; exit 1; }

mkdir -p "$tmp/base/system/apex" "$tmp/base/system/bin" "$tmp/base/system/framework" "$tmp/base/system/lib64" "$tmp/base/system/fonts" "$tmp/base/empty"
echo art > "$tmp/base/system/apex/com.android.art.apex"
echo wifi > "$tmp/base/system/apex/com.android.wifi.apex"
echo libc > "$tmp/base/system/lib64/libc.so"
echo font > "$tmp/base/system/fonts/a.ttf"
echo framework > "$tmp/base/system/framework/framework.jar"
echo rc > "$tmp/base/system/bin/tool"
echo jar > "$tmp/base/system/framework/services.jar"
ln -s bin "$tmp/base/system/xbin"
chmod 750 "$tmp/base/system/bin"
echo sh > "$tmp/base/system/bin/sh"

tree() {
  rm -rf "$1"
  cp -a "$tmp/base" "$1"
  mkdir -p "$1/system/framework/arm64" "$1/system/product/app/Chromium" "$1/system/product/app/webview" \
    "$1/system/priv-app/GmsCore" "$1/system/priv-app/PopcanDevice" "$1/system/etc/ours"
  echo boot > "$1/system/framework/arm64/boot.art"
  echo chromium > "$1/system/product/app/Chromium/Chromium.apk"
  echo webview > "$1/system/product/app/webview/webview.apk"
  echo gms > "$1/system/priv-app/GmsCore/GmsCore.apk"
  echo "$2" > "$1/system/priv-app/PopcanDevice/PopcanDevice.apk"
  echo patched > "$1/system/framework/services.jar"
}
digest() { tar -C "$1" --sort=name --numeric-owner -cf - . | sha256sum; }

tree "$tmp/one" first
sh "$here/split.sh" "$tmp/one" "$tmp/base" "$tmp/out1" >/dev/null || fail "split.sh refused a clean tree"
sleep 1
tree "$tmp/two" second
sh "$here/split.sh" "$tmp/two" "$tmp/base" "$tmp/out2" >/dev/null || fail "split.sh refused the next build"

for l in 01-apex 02-apex 03-libraries 04-fonts 05-framework 06-base 07-boot-image 08-services-jar 09-chromium 10-webview 11-services; do
  [ "$(digest "$tmp/out1/$l")" = "$(digest "$tmp/out2/$l")" ] || fail "$l changed with the system app"
done
[ "$(digest "$tmp/out1/12-popcan")" != "$(digest "$tmp/out2/12-popcan")" ] || fail "the new system app is in no layer"
[ -f "$tmp/out1/01-apex/system/apex/com.android.art.apex" ] && [ -f "$tmp/out1/02-apex/system/apex/com.android.wifi.apex" ] && [ -d "$tmp/out1/06-base/empty" ] && [ -L "$tmp/out1/06-base/system/xbin" ] || fail "the base layer misses files"
[ -f "$tmp/out1/08-services-jar/system/framework/services.jar" ] && [ ! -e "$tmp/out1/05-framework/system/framework/services.jar" ] || fail "a patched file is in the base layer"
[ -d "$tmp/out1/12-popcan/system/etc/ours" ] || fail "a new empty directory is lost"
[ "$(stat -c %a "$tmp/out1/06-base/system/bin")" = 750 ] || fail "a directory lost its mode"
echo mended > "$tmp/two/system/bin/tool"
sh "$here/split.sh" "$tmp/two" "$tmp/base" "$tmp/out4" >/dev/null || fail "split.sh refused a patched tool"
for l in 01-apex 02-apex 03-libraries 04-fonts 05-framework 07-boot-image 08-services-jar 09-chromium 10-webview 11-services; do
  [ "$(digest "$tmp/out2/$l")" = "$(digest "$tmp/out4/$l")" ] || fail "$l changed with a tool of the base"
done
[ -f "$tmp/out4/12-popcan/system/bin/tool" ] && [ ! -e "$tmp/out4/06-base/system/bin/tool" ] || fail "a patched tool is in the base layer"
rm -rf "$tmp/two/system/product/app/Chromium"
if sh "$here/split.sh" "$tmp/two" "$tmp/base" "$tmp/out3" >/dev/null 2>&1; then fail "an image without a browser passed"; fi
echo "build/layers: ok"
