#!/bin/sh
# Builds gralloc.popcan.so, the guest-mode gralloc module that adds YUV 4:2:0
# and BLOB buffers on top of the base image's gralloc.
set -eu
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
case "${TARGETARCH:-amd64}" in
  amd64) TRIPLE=x86_64-linux-android ;;
  arm64) TRIPLE=aarch64-linux-android ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
mkdir -p /out/lib64/hw
"$TC/${TRIPLE}33-clang" -std=c11 -O2 -fPIC -shared -fvisibility=hidden -Wall -Wextra -Werror \
  -Wl,--no-undefined -Wl,-soname,gralloc.popcan.so -o /out/lib64/hw/gralloc.popcan.so /w/gralloc.c -ldl -llog
"$TC/llvm-strip" /out/lib64/hw/gralloc.popcan.so
