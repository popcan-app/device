#!/bin/sh
# Builds the library that keeps apps away from init's property service.
set -eu
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
case "${TARGETARCH:-amd64}" in
  amd64) CC="$TC/x86_64-linux-android30-clang" ;;
  arm64) CC="$TC/aarch64-linux-android30-clang" ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
"$TC/llvm-nm" -D --undefined-only /in/init > /tmp/used
for f in getsockopt clearenv; do
  grep -q " $f@" /tmp/used || { echo "init: /init doesn't call $f any more" >&2; exit 1; }
done
mkdir -p /out/system/lib64
"$CC" -std=c11 -shared -fPIC -O2 -Wall -Wextra -Werror -o /out/system/lib64/libpopcan_init.so /w/peer.c
"$TC/llvm-strip" /out/system/lib64/libpopcan_init.so
chmod 644 /out/system/lib64/libpopcan_init.so
