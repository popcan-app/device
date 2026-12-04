#!/bin/sh
# Downloads frida-server $FRIDA_VERSION for TARGETARCH, checks the checksum
# and the ELF machine, and renames the abstract socket zygote's children
# report to from /frida-zymbiote-<id> to /pcinstr-zygote-<id> (same length,
# every occurrence: the server's name and the zymbiote payloads'), so no
# socket an app can list carries Frida's name. Writes /out/pcinstr.
set -eu
case "$TARGETARCH" in
  amd64) arch=x86_64 sum=$FRIDA_SHA256_AMD64 machine=3e00 ;;
  arm64) arch=arm64 sum=$FRIDA_SHA256_ARM64 machine=b700 ;;
  *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;;
esac
cd /tmp
curl -fsSLo server.xz "https://github.com/frida/frida/releases/download/$FRIDA_VERSION/frida-server-$FRIDA_VERSION-android-$arch.xz"
echo "$sum  server.xz" | sha256sum -c -
xz -d server.xz
[ "$(od -An -tx1 -j18 -N2 server | tr -d ' \n')" = "$machine" ]
before=$(grep -c -a -o /frida-zymbiote- server)
[ "$before" -ge 2 ]
mkdir -p /out
perl -pe 's|/frida-zymbiote-|/pcinstr-zygote-|g' server > /out/pcinstr
[ "$(grep -c -a -o /frida-zymbiote- /out/pcinstr || true)" = 0 ]
[ "$(grep -c -a -o /pcinstr-zygote- /out/pcinstr)" = "$before" ]
[ "$(stat -c %s server)" = "$(stat -c %s /out/pcinstr)" ]
chmod 755 /out/pcinstr
