#!/bin/sh
# Builds the NFC HAL in /w against its AIDL NDK stubs (nfc V2) and the
# image's libbinder_ndk and liblog; the NCI controller is compiled in.
set -eu
cd /w
TC=/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin
API=33
case "${TARGETARCH:-amd64}" in
  amd64) TRIPLE=x86_64-linux-android ;;
  arm64) TRIPLE=aarch64-linux-android ;;
  *) echo "unsupported TARGETARCH: ${TARGETARCH:-}" >&2; exit 1 ;;
esac
CXX="$TC/${TRIPLE}$API-clang++"
dir=hardware-interfaces/nfc/aidl/aidl_api/android.hardware.nfc/2
hash=$(tail -1 "$dir/.hash")
mkdir -p gen/src gen/include obj /out/bin/hw
find "$dir" -name '*.aidl' | while read -r f; do
  ./build-tools/aidl --lang=ndk --min_sdk_version 33 --structured --stability=vintf --version 2 --hash "$hash" -I "$dir" -h gen/include -o gen/src "$f"
done
INC="-Igen/include -Inative/libs/binder/ndk/include_cpp -Inative/libs/binder/ndk/include_platform -Inative/libs/binder/ndk/include_ndk -Isrc -Isrc/include"
find gen/src -name '*.cpp' | sort | nl -w1 -s' ' | \
  xargs -P "$(nproc)" -n 2 sh -c '"$1" -std=c++17 -O2 -fPIC -D__ANDROID_VENDOR__ $2 -c "$4" -o "obj/gen_$3.o"' _ "$CXX" "$INC"
for s in nfc controller; do
  "$CXX" -std=c++20 -O2 -fPIC -Wall -Wextra -Werror -D__ANDROID_VENDOR__ $INC -c "src/$s.cpp" -o "obj/$s.o"
done
"$CXX" -static-libstdc++ -fuse-ld=lld -Wl,--no-undefined -Wl,--allow-shlib-undefined \
  -o /out/bin/hw/android.hardware.nfc-service.popcan obj/*.o lib/libbinder_ndk.so lib/liblog.so
"$TC/llvm-strip" /out/bin/hw/android.hardware.nfc-service.popcan
