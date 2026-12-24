#!/bin/sh
# Sets the ABIs in the vendor, ODM and system build.props:
# abi.sh <arch> <ndk translation on|off> <translation prop> <vendor> <odm> <system>.
# arm64 keeps arm64-v8a. redroid's amd64 base names arm64-v8a too and loads
# a native bridge it doesn't ship (libnb.so): with translation on it becomes
# libndk_translation from the emulator image, otherwise arm64-v8a is dropped.
set -eu
arch=$1 translate=$2 ndkprop=$3 vendor=$4 odm=$5 system=$6
for f in "$vendor" "$odm" "$system"; do
  if grep -E '^ro\.[a-z]+\.product\.cpu\.abilist32=.+' "$f"; then echo "abi.sh: $f names a 32-bit ABI" >&2; exit 1; fi
done
if [ "$arch" = arm64 ]; then
  grep -qx 'ro.vendor.product.cpu.abilist=arm64-v8a' "$vendor"
  exit 0
fi
[ "$arch" = amd64 ]
grep -qx 'ro.vendor.product.cpu.abilist=x86_64,arm64-v8a' "$vendor"
grep -qx 'ro.odm.product.cpu.abilist=x86_64,arm64-v8a' "$odm"
grep -qx 'ro.system.product.cpu.abilist=x86_64,arm64-v8a' "$system"
grep -qx 'ro.dalvik.vm.native.bridge=libnb.so' "$vendor"
grep -qx 'ro.enable.native.bridge.exec=1' "$vendor"
sed -i 's/^ro.enable.native.bridge.exec=1$/ro.enable.native.bridge.exec=0/' "$vendor"
if [ "$translate" = on ]; then
  sed -i 's/^ro.dalvik.vm.native.bridge=libnb.so$/ro.dalvik.vm.native.bridge=libndk_translation.so/' "$vendor"
  cat "$ndkprop" >> "$vendor"
  exit 0
fi
sed -i -e 's/^ro.dalvik.vm.native.bridge=libnb.so$/ro.dalvik.vm.native.bridge=0/' -e '/^ro.dalvik.vm.isa.arm64=/d' "$vendor"
for f in "$vendor" "$odm" "$system"; do
  sed -i -E 's/^(ro\.[a-z]+\.product\.cpu\.abilist(64)?)=x86_64,arm64-v8a$/\1=x86_64/' "$f"
  if grep 'arm64-v8a' "$f"; then echo "abi.sh: $f still names arm64-v8a" >&2; exit 1; fi
done
