#!/bin/sh
# Builds empty stand-ins for the two adb libraries libandroid_servers.so links against.
set -eu
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
case "${TARGETARCH:-amd64}" in
  amd64) TRIPLE=x86_64-linux-android ;;
  arm64) TRIPLE=aarch64-linux-android ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
out=/out/system/lib64
mkdir -p "$out"
used=$("$TC/llvm-nm" -D --undefined-only /in/libandroid_servers.so | sed -n 's/^ *U \(pairing_[^@]*\).*/\1/p' | sort | tr '\n' ' ')
[ "$used" = "pairing_server_destroy pairing_server_new_no_cert pairing_server_start " ] || { echo "adb: libandroid_servers.so uses $used" >&2; exit 1; }
"$TC/${TRIPLE}33-clang" -std=c11 -O2 -fPIC -shared -Wall -Wextra -Werror -Wl,--version-script=/w/pairing.map \
  -Wl,-soname,libadb_pairing_server.so -o "$out/libadb_pairing_server.so" /w/pairing.c
"$TC/${TRIPLE}33-clang" -shared -Wl,-soname,libadb_pairing_connection.so -o "$out/libadb_pairing_connection.so" -x c /dev/null
"$TC/llvm-strip" "$out"/*.so
