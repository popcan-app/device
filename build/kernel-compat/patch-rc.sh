#!/bin/sh
# Rewrites the image's init files in /in for Android 16 on a mainline kernel:
# netbpfload through popcan_netbpfload, CAP_BPF for netd, and the ashmem
# shim for vendor services, which load it by name from /vendor instead of
# the global LD_PRELOAD (popcan-ashmem.rc) path.
set -eu
cd "${1:-/in}"
grep -q '^    exec_start bpfloader$' system/etc/init/hw/init.rc
sed -i 's/^    exec_start bpfloader$/    exec_start popcan_netbpfload/' system/etc/init/hw/init.rc
grep -q '^    capabilities CHOWN .* NET_ADMIN ' system/etc/init/netd.rc
sed -i 's/^\(    capabilities CHOWN .*\)$/\1 BPF/' system/etc/init/netd.rc
grep -q ' NET_ADMIN .* BPF$' system/etc/init/netd.rc
for f in $(find . -name '*.rc'); do
  case "$f" in ./vendor/*) part=vendor ;; *) part=system ;; esac
  : > /tmp/rc
  add=""
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
    "service "*)
      set -- $line
      add=""
      [ "$part" != vendor ] || add=libpopcan_ashmem.so
      ;;
    esac
    printf '%s\n' "$line" >> /tmp/rc
    case "$line" in *\\) ;; *) [ -z "$add" ] || { printf '    setenv LD_PRELOAD %s\n' "$add" >> /tmp/rc; add=""; } ;; esac
  done < "$f"
  cmp -s "$f" /tmp/rc || cp /tmp/rc "$f"
done
for f in $(grep -rlE '^ *exec(_background)? .*-- /(vendor|odm)/' .); do
  sed -i -E 's#^( *exec(_background)? .*-- )(/(vendor|odm)/)#\1/system/bin/env LD_PRELOAD=libpopcan_ashmem.so \3#' "$f"
done
if grep -rE '^ *exec(_background)? .*-- /(vendor|odm)/' .; then echo "patch-rc.sh: a vendor command runs without the ashmem shim" >&2; exit 1; fi
grep -rq 'setenv LD_PRELOAD libpopcan_ashmem.so' vendor/etc/init
if grep -rh -B1 '^    setenv LD_PRELOAD' . | grep '\\$'; then echo "patch-rc.sh: setenv splits a continued line" >&2; exit 1; fi
find . -type d -exec chmod 755 {} +
find . -type f -exec chmod 644 {} +
