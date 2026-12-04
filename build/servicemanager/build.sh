#!/bin/sh
# Builds the shim that stops servicemanager reloading service_contexts on
# every lookup while SELinux is disabled.
set -eu
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
case "${TARGETARCH:-amd64}" in
  amd64) CC64="$TC/x86_64-linux-android30-clang" ;;
  arm64) CC64="$TC/aarch64-linux-android30-clang" ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
mkdir -p /out/system/lib64
"$CC64" -shared -fPIC -O2 -Wall -Werror -o /out/system/lib64/libpopcan_selinux.so /w/selinux.c
"$TC/llvm-strip" /out/system/lib64/libpopcan_selinux.so
chmod 644 /out/system/lib64/libpopcan_selinux.so
