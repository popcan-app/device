#!/bin/sh
# no-translation.sh <rootfs> <ndk translation on|off> <version>: fails when the finished system holds
# a translator of ARM code. Google's licence does not let us pass one on, so only a local build
# (version dev) that asked for it may have one.
set -eu
root=$1 translate=$2 version=$3
[ -d "$root/system" ] || { echo "no-translation: $root holds no system" >&2; exit 1; }
if [ "$translate" != off ]; then
  if [ "$version" = dev ]; then exit 0; fi
  echo "no-translation: $version is a build to publish, NDK_TRANSLATION must be off" >&2
  exit 1
fi
found=$(find "$root" \( -iname '*ndk_translation*' -o -iname '*berberis*' -o -iname '*houdini*' -o -name libnb.so \
  -o -path '*/bin/arm64' -o -path '*/lib64/arm64' -o -name 'ld.config.arm64.txt' \) -print)
props=$(find "$root" -name '*.prop' -type f -exec grep -HiE '^[^#]*(ndk_translation|berberis|houdini|native\.bridge=lib)' {} + || true)
if [ -n "$found$props" ]; then
  echo "no-translation: the system holds a translator of ARM code:" >&2
  printf '%s\n' "$found" "$props" >&2
  exit 1
fi
