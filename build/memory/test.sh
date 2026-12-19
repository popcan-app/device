#!/bin/sh
# Tests lmkd.sh and services.sh against the fixtures in testdata.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "build/memory: $*" >&2; exit 1; }

mkdir "$tmp/out"
sh "$here/services.sh" "$here/testdata" "$tmp/out" || fail "services.sh refused the fixtures"
for f in perfetto.rc traced_perf.rc heapprofd.rc dmesgd.rc profcollectd.rc llkd.rc; do
  ! grep -Eq '^    (start|exec_background) ' "$tmp/out/$f" || fail "$f still starts a daemon"
  [ "$(grep -c '^service ' "$tmp/out/$f")" = "$(grep -c '^service ' "$here/testdata/$f")" ] || fail "$f lost a service"
done
grep -qx '    stop traced_probes' "$tmp/out/perfetto.rc" || fail "stop lines must stay"
grep -qx '    setprop dmesgd.start 0' "$tmp/out/dmesgd.rc" || fail "other commands must stay"
grep -q 'onrestart exec_background' "$tmp/out/heapprofd.rc" || fail "onrestart lines must stay"

cp -r "$here/testdata" "$tmp/new"
printf 'on property:sys.boot_completed=1\n    start traced\n    start traced_new\n' >> "$tmp/new/perfetto.rc"
mkdir "$tmp/out2"
if sh "$here/services.sh" "$tmp/new" "$tmp/out2" 2>/dev/null; then fail "a new start trigger upstream must fail the build"; fi

cp -r "$here/testdata" "$tmp/gone"
grep -v 'start dmesgd' "$here/testdata/dmesgd.rc" > "$tmp/gone/dmesgd.rc"
mkdir "$tmp/out3"
if sh "$here/services.sh" "$tmp/gone" "$tmp/out3" 2>/dev/null; then fail "a trigger gone upstream must fail the build"; fi

printf 'ro.build.version.sdk=36\n' > "$tmp/system.prop"
printf 'ro.hardware.gralloc=cros\n' > "$tmp/vendor.prop"
sh "$here/lmkd.sh" "$here/lmkd.prop" "$tmp/vendor.prop" "$tmp/system.prop" || fail "lmkd.sh refused a clean vendor build.prop"
[ "$(grep -c '^ro\.lmk\.' "$tmp/vendor.prop")" = "$(wc -l < "$here/lmkd.prop" | tr -d ' ')" ] || fail "not every lmkd setting was appended"
for want in use_psi=true use_minfree_levels=false lowmem_min_oom_score=1001 kill_heaviest_task=true; do
  grep -qx "ro.lmk.$want" "$tmp/vendor.prop" || fail "missing ro.lmk.$want"
done
if sh "$here/lmkd.sh" "$here/lmkd.prop" "$tmp/vendor.prop" "$tmp/system.prop" 2>/dev/null; then fail "lmkd.sh must refuse a build.prop that already sets ro.lmk"; fi
printf 'ro.build.version.sdk=36\nro.lmk.debug=true\n' > "$tmp/system2.prop"
printf '' > "$tmp/vendor2.prop"
if sh "$here/lmkd.sh" "$here/lmkd.prop" "$tmp/vendor2.prop" "$tmp/system2.prop" 2>/dev/null; then fail "lmkd.sh must refuse a system build.prop that sets ro.lmk"; fi
printf 'ro.lmk.use_psi=true\npersist.sys.x=1\n' > "$tmp/bad.prop"
printf '' > "$tmp/vendor3.prop"
if sh "$here/lmkd.sh" "$tmp/bad.prop" "$tmp/vendor3.prop" "$tmp/system.prop" 2>/dev/null; then fail "lmkd.sh must refuse a property outside ro.lmk"; fi
echo "build/memory: ok"
