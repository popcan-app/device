#!/bin/sh
# Puts popcan-iptables-restore in front of iptables-restore and
# ip6tables-restore, which are links to the multi-call iptables in /bin-in.
set -eu
mkdir -p /out/system/bin/popcan-xtables
for n in iptables-restore ip6tables-restore; do
  [ "$(readlink "/bin-in/$n")" = iptables ]
  ln -s popcan-iptables-restore "/out/system/bin/$n"
  ln -s /system/bin/iptables "/out/system/bin/popcan-xtables/$n"
done
[ -f /bin-in/iptables ]
[ ! -e /bin-in/popcan-xtables ]
cp /netd/popcan-iptables-restore /out/system/bin/
chmod 755 /out/system/bin /out/system/bin/popcan-xtables /out/system/bin/popcan-iptables-restore
