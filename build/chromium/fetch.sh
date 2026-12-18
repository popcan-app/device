#!/bin/sh
# Downloads the Chromium and WebView APKs of Chromium $V from popcan-app/browser
# release $TAG for TARGETARCH into /out and checks the checksum, package, signer
# and native libraries: chromium-<v>-<arch>.apk and webview-<v>-<arch>.apk.
set -eu
TAG=$CHROMIUM_RELEASE
V=$CHROMIUM_VERSION
REPO=${CHROMIUM_REPO:-popcan-app/browser}
case "$TARGETARCH" in
  amd64) arch=x86_64 abi=x86_64 cs=$CHROMIUM_SHA256_AMD64 ws=$WEBVIEW_SHA256_AMD64 ;;
  arm64) arch=arm64 abi=arm64-v8a cs=$CHROMIUM_SHA256_ARM64 ws=$WEBVIEW_SHA256_ARM64 ;;
  *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;;
esac
cert=${CHROMIUM_CERT:-4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334}
mkdir -p /out
for spec in "chromium org.chromium.chrome $cs" "webview com.android.webview $ws"; do
  set -- $spec
  f=/out/$1.apk
  curl -fsSLo "$f" "https://github.com/$REPO/releases/download/$TAG/$1-$V-$arch.apk"
  echo "$3  $f" | sha256sum -c -
  [ "$(aapt2 dump packagename "$f")" = "$2" ]
  apksigner verify --print-certs "$f" | grep -q "SHA-256 digest: $cert"
  python3 - "$f" "$abi" <<'PY'
import sys, zipfile
apk, abi = sys.argv[1], sys.argv[2]
libs = [i for i in zipfile.ZipFile(apk).infolist() if i.filename.startswith("lib/") and i.filename.endswith(".so")]
assert libs, "no native libraries"
for i in libs:
    assert i.filename.split("/")[1] == abi, i.filename
    assert i.compress_type == zipfile.ZIP_STORED, i.filename + " is compressed"
PY
  chmod 644 "$f"
done
