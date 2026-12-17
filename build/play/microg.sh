#!/bin/sh
set -eu
case "$TARGETARCH" in
  amd64) arch=x86_64 abi=x86_64 gms=$GMS_SHA256_AMD64 vending=$VENDING_SHA256_AMD64 ;;
  arm64) arch=arm64 abi=arm64-v8a gms=$GMS_SHA256_ARM64 vending=$VENDING_SHA256_ARM64 ;;
  *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;;
esac
base=https://github.com/popcan-app/services/releases/download/$SERVICES_VERSION
sh /fetch.sh "$base/gms-$SERVICES_VERSION-$arch.apk" "$gms" com.google.android.gms "$SERVICES_CERT_SHA256" "$abi" /out/GmsCore.apk
sh /fetch.sh "$base/vending-$SERVICES_VERSION-$arch.apk" "$vending" com.android.vending "$SERVICES_CERT_SHA256" none /out/FakeStore.apk
