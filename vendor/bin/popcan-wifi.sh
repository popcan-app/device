#!/system/bin/sh

DIR=/data/vendor/wifi

ns=$(unshare -n sleep 2147483647 >/dev/null 2>&1 & echo $!)
echo "$$" > $DIR/router.pid
R="nsenter --net=/proc/$ns/ns/net --"
until $R true; do sleep 0.02; done

ip link add wifiup type veth peer name wifiup-peer netns $ns
ip link add uplink0 type veth peer name mobile0 netns $ns
ip link add cell0 type veth peer name cellpeer0 netns $ns
ip addr add 10.254.0.1/30 dev wifiup
ip link set wifiup up
$R ip link set lo up
$R ip addr add 10.254.0.2/30 dev wifiup-peer
$R ip link set wifiup-peer up
$R ip route add default via 10.254.0.1
$R ip addr add 192.168.78.1/24 dev mobile0
$R ip addr add 192.168.79.1/24 dev cellpeer0
$R sysctl -qw net.ipv4.ip_forward=1
$R /vendor/bin/popcan-net -masquerade wifiup-peer

up=$(ip -4 route show table main default | awk '{print $5; exit}')
up=${up:-eth0}
/vendor/bin/popcan-net -masquerade "$up" -masquerade-src 10.254.0.0/30

$R ip link set mobile0 up
$R ip link set cellpeer0 up
dns=$(sed -n 's/^nameserver \([0-9.]*\).*/\1/p' /etc/resolv.conf 2>/dev/null | head -1)

until [ "$(getprop init.svc.netd)" = running ] && ndc ipfwd enable popcan >/dev/null 2>&1; do sleep 0.05; done
ip rule add iif wifiup lookup main pref 9500
forward() { iptables -w -C oem_fwd "$@" 2>/dev/null || iptables -w -A oem_fwd "$@"; }
forward -i wifiup -o "$up" -j ACCEPT
forward -i "$up" -o wifiup -m state --state RELATED,ESTABLISHED -j ACCEPT
ip rule add to 10.254.0.0/30 lookup main pref 9501
# Android's dnsmasq polls stdin and exits on EOF.
rm -f "$DIR/stdin" && mkfifo "$DIR/stdin"
setprop vendor.popcan.wifi 1
router=$(readlink "/proc/$ns/ns/net")
( (until [ "$(readlink "/proc/$$/ns/net")" = "$router" ]; do [ -d "/proc/$$" ] || break; sleep 0.1; done; kill "$ns") </dev/null >/dev/null 2>&1 & )
exec nsenter --net="/proc/$ns/ns/net" -- dnsmasq -k --no-resolv --no-ping --dhcp-authoritative --port=0 --bind-interfaces \
  --interface=mobile0 --dhcp-range=192.168.78.10,192.168.78.50,1h \
  --interface=cellpeer0 --dhcp-range=192.168.79.10,192.168.79.50,1h \
  --dhcp-option=6,${dns:-1.1.1.1} \
  --dhcp-leasefile=$DIR/dnsmasq.leases --pid-file= --user=root <> "$DIR/stdin"
