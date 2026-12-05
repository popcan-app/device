#!/system/bin/sh

L="/vendor/popcan-net/lib/ld-musl.so.1 --library-path /vendor/popcan-net/lib"
NFT="$L /vendor/popcan-net/nft"
HOSTAPD="$L /vendor/popcan-net/hostapd"
DIR=/data/vendor/wifi
SSID=$(getprop ro.popcan.wifi_ssid)
SSID=${SSID:-FizzBuzz}

mac() {
  v=$(getprop "ro.popcan.$1")
  if [ -z "$v" ]; then
    [ -s "$DIR/$1" ] || od -An -tx1 -N5 /dev/urandom | tr -d ' \n' | sed 's/^/02/; s/../&:/g; s/:$//' > "$DIR/$1"
    v=$(cat "$DIR/$1")
  fi
  echo "$v"
}

unshare -n sleep 2147483647 &
ns=$!
echo $ns > $DIR/router.pid
R="nsenter --net=/proc/$ns/ns/net --"
until $R true; do sleep 0.1; done

ip link add wifiup type veth peer name wifiup-peer netns $ns
ip link add eth1 type veth peer name mobile0 netns $ns
ip addr add 10.254.0.1/30 dev wifiup
ip link set wifiup up
$R ip link set lo up
$R ip addr add 10.254.0.2/30 dev wifiup-peer
$R ip link set wifiup-peer up
$R ip route add default via 10.254.0.1
$R ip addr add 192.168.78.1/24 dev mobile0
$R sysctl -qw net.ipv4.ip_forward=1
$R $NFT -f - <<EOF
table ip popcan {
  chain postrouting {
    type nat hook postrouting priority srcnat;
    oifname "wifiup-peer" masquerade
  }
}
EOF
$NFT -f - <<EOF
table ip popcan {
  chain postrouting {
    type nat hook postrouting priority srcnat;
    ip saddr 10.254.0.0/30 oifname "eth0" masquerade
  }
}
EOF

dhcp="--interface=mobile0 --dhcp-range=192.168.78.10,192.168.78.50,1h"
if /vendor/bin/mac80211_create_radios 2 4660 && ap=$(cat /sys/class/net/wlan1/phy80211/name) && iw phy "$ap" set netns $ns; then
  wifi=1
  ip link set wlan0 down
  ip link set wlan0 address "$(mac wifi_mac)"
  setprop vendor.popcan.wifi.join pending
  $R ip addr add 192.168.77.1/24 dev wlan1
  printf 'interface=wlan1\ndriver=nl80211\nssid=%s\nhw_mode=g\nchannel=6\n' "$SSID" > $DIR/hostapd.conf
  $R $HOSTAPD $DIR/hostapd.conf &
  dhcp="$dhcp --interface=wlan1 --dhcp-range=192.168.77.10,192.168.77.50,1h"
else
  $R ip link set mobile0 up
fi
dns=$(sed -n 's/^nameserver \([0-9.]*\).*/\1/p' /etc/resolv.conf 2>/dev/null | head -1)
sleep 2147483647 | $R dnsmasq -k --no-resolv --no-ping --dhcp-authoritative --port=0 --bind-interfaces $dhcp --dhcp-option=6,${dns:-1.1.1.1} \
  --dhcp-leasefile=$DIR/dnsmasq.leases --pid-file= --user=root &

until [ "$(getprop init.svc.netd)" = running ] && ndc ipfwd enable popcan >/dev/null 2>&1; do sleep 1; done
ip rule add iif wifiup lookup main pref 9500
ip rule add to 10.254.0.0/30 lookup main pref 9501
for a in $(ip -4 -o addr show dev eth0 | awk '{print $4}' | cut -d/ -f1); do ip rule add from "$a" lookup main pref 9502; done
for n in $(ip -4 route show table main dev eth0 scope link | awk '{print $1}'); do ip rule add to "$n" lookup main pref 9503; done
[ -z "$wifi" ] || setprop vendor.popcan.wifi 1

until_ok() {
  i=0
  until "$@"; do
    i=$((i + 1))
    [ $i -lt 300 ] || return 1
    sleep 0.2
  done
}
sdk=$(getprop ro.build.version.sdk)
wifi_svc() {
  [ "${sdk:-0}" -gt 31 ] || [ "$(getprop sys.boot_completed)" = 1 ] || return 1
  cmd wifi status >/dev/null 2>&1
}
wifi_on() {
  cmd wifi status 2>/dev/null | grep -q "Wifi is enabled" && return
  cmd wifi set-wifi-enabled enabled >/dev/null 2>&1
  return 1
}
wifi_join() {
  out=$(cmd wifi connect-network "$SSID" open -r none 2>&1) || return 1
  ! echo "$out" | grep -qi "fail\|error\|exception"
}
if [ -n "$wifi" ]; then
  if until_ok wifi_svc && until_ok wifi_on && until_ok wifi_join; then
    setprop vendor.popcan.wifi.join done
  else
    setprop vendor.popcan.wifi.join failed
  fi
fi
wait
