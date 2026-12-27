#!/usr/bin/env bash
# Tests bump-browser.sh against a fake release, with stand-ins for gh, apksigner and aapt2.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fail() { echo "bump-browser: $*" >&2; exit 1; }

v=200.0.1.2
mkdir -p "$tmp/bin" "$tmp/release"
echo apk > "$tmp/release/chromium-$v-arm64.apk"
real=$(shasum -a 256 "$tmp/release/chromium-$v-arm64.apk" | cut -d' ' -f1)
other=$(printf '1%.0s' {1..64})
pinned=$(sed -nE 's/^cert=.*:-([0-9a-f]{64})\}$/\1/p' "$root/build/chromium/fetch.sh")
cat > "$tmp/bin/gh" <<'GH'
#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  "release view") echo "chromium-$V-x86_64.apk" ;;
  "release download")
    while [ $# -gt 0 ]; do
      case $1 in --pattern) p=$2 ;; --dir) d=$2 ;; esac
      shift
    done
    cp "$RELEASE/$p" "$d/" ;;
  "attestation verify")
    [[ "$4 $5 $6" == "--repo popcan-app/browser --cert-identity-regex" && ${3##*/} != "${UNATTESTED:-}" ]]
    [[ "https://github.com/popcan-app/browser/.github/workflows/stage.yml@refs/heads/main" =~ $7 ]]
    [[ ! "https://github.com/popcan-app/browser/.github/workflows/stage.yml@refs/heads/other" =~ $7 ]] ;;
  *) exit 2 ;;
esac
GH
printf '#!/bin/sh\nfor c in $CERTS; do echo "Signer: certificate SHA-256 digest: $c"; done\n' > "$tmp/bin/apksigner"
cat > "$tmp/bin/aapt2" <<'AAPT'
#!/bin/sh
for mark in ${META:-FETCH DELETE}; do cat <<M
        E: meta-data (line=9)
          A: http://schemas.android.com/apk/res/android:name(0x01010003)="app.popcan.browser.$mark" (Raw: "app.popcan.browser.$mark")
          A: http://schemas.android.com/apk/res/android:value(0x01010024)=1
M
done
AAPT
chmod +x "$tmp/bin/"*

bump() {
  rm -rf "$tmp/repo"
  mkdir -p "$tmp/repo/scripts" "$tmp/repo/versions" "$tmp/repo/build/chromium"
  for f in scripts/bump-browser.sh versions/16.yaml build/chromium/fetch.sh NOTICE AGENTS.md; do cp "$root/$f" "$tmp/repo/$f"; done
  printf '%s  chromium-%s-x86_64.apk\n%s  webview-%s-x86_64.apk\n' "$other" $v "$other" $v > "$tmp/release/SHA256SUMS-x86_64.txt"
  printf '%s  chromium-%s-arm64.apk\n%s  webview-%s-arm64.apk\n' "${SUM:-$real}" $v "$other" $v > "$tmp/release/SHA256SUMS-arm64.txt"
  PATH="$tmp/bin:$PATH" V=$v RELEASE="$tmp/release" CERTS="${CERTS:-$pinned}" bash "$tmp/repo/scripts/bump-browser.sh" popcan-app/browser v9.9.9 >/dev/null 2>&1
}
refused() {
  if bump; then fail "took $1"; fi
  cmp -s "$root/versions/16.yaml" "$tmp/repo/versions/16.yaml" && cmp -s "$root/build/chromium/fetch.sh" "$tmp/repo/build/chromium/fetch.sh" || fail "changed the pins for $1"
}

bump || fail "refused a good release"
grep -qx "  version: $v" "$tmp/repo/versions/16.yaml" || fail "the new version is not pinned"
cmp -s "$root/build/chromium/fetch.sh" "$tmp/repo/build/chromium/fetch.sh" || fail "changed the certificate"
CERTS=$other refused "another certificate"
META=DELETE refused "a browser that sends no requests without a page"
META=FETCH refused "a browser that deletes no session"
CERTS="$pinned $other" refused "a second signer"
SUM=$other refused "an APK that is not in the checksums"
for arch in x86_64 arm64; do
  export UNATTESTED=SHA256SUMS-$arch.txt
  refused "$arch checksums without an attestation"
done
echo "bump-browser: ok"
