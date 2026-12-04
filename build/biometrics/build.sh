#!/bin/sh
# Builds the fingerprint and face HALs in /w: each links its own AIDL NDK
# stubs (fingerprint V4 needs biometrics.common V4, face V3 needs V3) and the
# image's libbinder_ndk and liblog in /w/lib.
set -eu
cd /w
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
API=33
case "${TARGETARCH:-amd64}" in
  amd64) TRIPLE=x86_64-linux-android ;;
  arm64) TRIPLE=aarch64-linux-android ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
I=hardware-interfaces
api() { echo "$I/$1/aidl/aidl_api/$2/$3"; }
build() {
  name=$1 src=$2; shift 2
  out=gen-$name
  inc=""
  for d in "$@"; do inc="$inc -I ${d%:*}"; done
  mkdir -p "$out/src" "$out/include" "obj-$name"
  for d in "$@"; do
    dir=${d%:*} ver=${d#*:}
    hash=$(tail -1 "$dir/.hash")
    find "$dir" -name '*.aidl' | while read -r f; do
      ./build-tools/aidl --lang=ndk --min_sdk_version 33 --structured --stability=vintf --version "$ver" --hash "$hash" $inc -h "$out/include" -o "$out/src" "$f"
    done
  done
  INC="-I$out/include -Inative/libs/binder/ndk/include_cpp -Inative/libs/binder/ndk/include_platform -Inative/libs/binder/ndk/include_ndk -Isrc -Isrc/include"
  find "$out/src" -name '*.cpp' | sort | nl -w1 -s' ' | \
    xargs -P "$(nproc)" -n 2 sh -c '"$1" -std=c++17 -O2 -fPIC -D__ANDROID_VENDOR__ $2 -c "$5" -o "$3/gen_$4.o"' _ "$TC/${TRIPLE}$API-clang++" "$INC" "obj-$name"
  "$TC/${TRIPLE}$API-clang++" -std=c++20 -O2 -fPIC -Wall -Werror -D__ANDROID_VENDOR__ $INC -c "src/$src" -o "obj-$name/main.o"
  mkdir -p /out/bin/hw
  "$TC/${TRIPLE}$API-clang++" -static-libstdc++ -fuse-ld=lld -Wl,--no-undefined -Wl,--allow-shlib-undefined \
    -o "/out/bin/hw/android.hardware.biometrics.$name-service.popcan" obj-$name/*.o lib/libbinder_ndk.so lib/liblog.so
  "$TC/llvm-strip" "/out/bin/hw/android.hardware.biometrics.$name-service.popcan"
}
build fingerprint fingerprint.cpp \
  "$(api biometrics/fingerprint android.hardware.biometrics.fingerprint 4):4" \
  "$(api biometrics/common android.hardware.biometrics.common 4):4" \
  "$(api keymaster android.hardware.keymaster 4):4"
build face face.cpp \
  "$(api biometrics/face android.hardware.biometrics.face 3):3" \
  "$(api biometrics/common android.hardware.biometrics.common 3):3" \
  "$(api common android.hardware.common 2):2" \
  "$(api keymaster android.hardware.keymaster 4):4"
