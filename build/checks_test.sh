#!/bin/sh
# Tests that the image build's own checks fail the build: set -e ignores a failing "! command".
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "build/checks: $*" >&2; exit 1; }

cd "$here/.."
if grep -nE '(^|;)[[:space:]]*(RUN |then |do |else )?! ' Dockerfile $(find build scripts vendor -name '*.sh') | grep -v '||'; then
  fail "a negated command never fails a script, write: if command; then exit 1; fi"
fi

props() {
  for p in vendor odm system; do
    printf 'ro.%s.product.cpu.abilist=%s\nro.%s.product.cpu.abilist32=\nro.%s.product.cpu.abilist64=%s\n' "$p" "$1" "$p" "$p" "$1" > "$tmp/$p"
  done
  printf 'ro.dalvik.vm.native.bridge=libnb.so\nro.enable.native.bridge.exec=1\n' >> "$tmp/vendor"
}
abi() { sh "$here/abi.sh" "$1" off /dev/null "$tmp/vendor" "$tmp/odm" "$tmp/system" >/dev/null 2>&1; }
props arm64-v8a
abi arm64 || fail "abi.sh refused a clean arm64 base"
echo 'ro.odm.product.cpu.abilist32=armeabi-v7a' >> "$tmp/odm"
if abi arm64; then fail "abi.sh took a base with a 32-bit ABI"; fi

if ! sed --version >/dev/null 2>&1; then
  echo "build/checks: ok (the checks that need GNU sed run on Linux only)"
  exit 0
fi

props x86_64,arm64-v8a
abi amd64 || fail "abi.sh refused a clean amd64 base"
props x86_64,arm64-v8a
echo 'ro.system.other.abi=arm64-v8a' >> "$tmp/system"
if abi amd64; then fail "abi.sh left arm64-v8a in an amd64 image"; fi

rc() {
  rm -rf "$tmp/in"
  mkdir -p "$tmp/in/system/etc/init/hw" "$tmp/in/vendor/etc/init"
  printf 'on late-init\n    exec_start bpfloader\n' > "$tmp/in/system/etc/init/hw/init.rc"
  printf 'service netd /system/bin/netd\n    capabilities CHOWN KILL NET_ADMIN NET_RAW\n' > "$tmp/in/system/etc/init/netd.rc"
  printf 'service x /vendor/bin/x \\\n    --flag\n    user root\non boot\n    exec -- /vendor/bin/y\n' > "$tmp/in/vendor/etc/init/x.rc"
  printf '%b' "$1" >> "$tmp/in/vendor/etc/init/x.rc"
  sh "$here/kernel-compat/patch-rc.sh" "$tmp/in" >/dev/null 2>&1
}
rc '' || fail "patch-rc.sh refused clean init files"
if rc 'on init\n    exec -- /system/bin/sh -- /vendor/bin/z -- /odm/bin/z\n'; then fail "patch-rc.sh left a vendor command without the shim"; fi
if rc 'on init\n    write /x a\\\\\n    setenv LD_PRELOAD y\n'; then fail "patch-rc.sh took a setenv inside a continued line"; fi
echo "build/checks: ok"
