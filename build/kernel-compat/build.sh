#!/bin/sh
# Builds the shims for Android 16 on a mainline kernel: uname() reporting an
# LTS version to netbpfload, and the ACK kernel's ashmem ioctls on memfds.
set -eu
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
case "${TARGETARCH:-amd64}" in
  amd64) CC64="$TC/x86_64-linux-android30-clang" ;;
  arm64) CC64="$TC/aarch64-linux-android30-clang" ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
mkdir -p /out/system/lib64 /out/vendor/lib64
"$CC64" -shared -fPIC -O2 -Wall -Werror -o /out/system/lib64/libpopcan_uname.so /w/uname.c
"$CC64" -shared -fPIC -O2 -Wall -Werror -o /out/system/lib64/libpopcan_ashmem.so /w/ashmem.c
cp /out/system/lib64/libpopcan_ashmem.so /out/vendor/lib64/
"$TC/llvm-strip" /out/system/lib64/*.so /out/vendor/lib64/*.so
