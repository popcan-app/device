#!/usr/bin/env bash
set -euo pipefail

repo=${1:-popcan-app/browser}
tag=${2:-}
root=$(cd "$(dirname "$0")/.." && pwd)
[[ $repo =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || { echo "unexpected repository: '$repo'" >&2; exit 1; }

if [[ -z $tag ]]; then
  tag=$(gh release view --repo "$repo" --json tagName -q .tagName)
fi
[[ -n $tag ]] || { echo "no release found in $repo" >&2; exit 1; }
[[ $tag =~ ^(v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)|[0-9]+(\.[0-9]+){3})$ ]] || { echo "unexpected release tag: '$tag'" >&2; exit 1; }

versions=$(gh release view "$tag" --repo "$repo" --json assets -q '.assets[].name' | sed -nE 's/^chromium-([0-9]+(\.[0-9]+){3})-x86_64\.apk$/\1/p' | sort -u)
[[ $versions =~ ^[0-9]+(\.[0-9]+){3}$ ]] || { echo "release $tag does not carry exactly one chromium-<version>-x86_64.apk: '$versions'" >&2; exit 1; }
v=$versions

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

builder="^https://github\\.com/${repo//./\\.}/\\.github/workflows/[a-z0-9_-]+\\.yml@refs/heads/main\$"
for arch in x86_64 arm64; do
  gh release download "$tag" --repo "$repo" --pattern "SHA256SUMS-$arch.txt" --dir "$tmp"
  gh attestation verify "$tmp/SHA256SUMS-$arch.txt" --repo "$repo" --cert-identity-regex "$builder" --deny-self-hosted-runners >/dev/null ||
    { echo "SHA256SUMS-$arch.txt of release $tag was not built by $repo's CI from main" >&2; exit 1; }
done

sha_of() {
  local f=$1 name=$2
  awk -v n="$name" '$2 == n { print $1 }' "$f"
}

cr_amd64=$(sha_of "$tmp/SHA256SUMS-x86_64.txt" "chromium-$v-x86_64.apk")
wv_amd64=$(sha_of "$tmp/SHA256SUMS-x86_64.txt" "webview-$v-x86_64.apk")
cr_arm64=$(sha_of "$tmp/SHA256SUMS-arm64.txt" "chromium-$v-arm64.apk")
wv_arm64=$(sha_of "$tmp/SHA256SUMS-arm64.txt" "webview-$v-arm64.apk")

for h in "$cr_amd64" "$wv_amd64" "$cr_arm64" "$wv_arm64"; do
  [[ $h =~ ^[0-9a-f]{64}$ ]] || { echo "invalid sha256 in release $tag: '$h'" >&2; exit 1; }
done

gh release download "$tag" --repo "$repo" --pattern "chromium-$v-arm64.apk" --dir "$tmp"
got=$(shasum -a 256 "$tmp/chromium-$v-arm64.apk" | cut -d' ' -f1)
[[ $got == "$cr_arm64" ]] || { echo "chromium-$v-arm64.apk of release $tag is not the file in SHA256SUMS-arm64.txt" >&2; exit 1; }
pinned=$(sed -nE 's/^cert=\$\{CHROMIUM_CERT:-([0-9a-f]{64})\}$/\1/p' "$root/build/chromium/fetch.sh")
[[ $pinned =~ ^[0-9a-f]{64}$ ]] || { echo "no pinned certificate in build/chromium/fetch.sh" >&2; exit 1; }
cert=$(apksigner verify --print-certs "$tmp/chromium-$v-arm64.apk" | sed -n 's/.*certificate SHA-256 digest: //p' | sort -u)
[[ $cert == "$pinned" ]] || { echo "release $tag is signed by '$cert', not by the pinned certificate $pinned; installed browsers can't be updated to it" >&2; exit 1; }

if [[ $tag != v1.0.* ]]; then
  manifest=$(aapt2 dump xmltree --file AndroidManifest.xml "$tmp/chromium-$v-arm64.apk")
  for mark in FETCH DELETE; do
    grep -A1 "\"app\.popcan\.browser\.$mark\"" <<<"$manifest" | grep -Eq 'value\(0x[0-9a-f]+\)=1$' ||
      { echo "release $tag does not announce app.popcan.browser.$mark=1: web.fetch or the deletion of a session would be missing" >&2; exit 1; }
  done
fi

python3 - "$root" "$repo" "$tag" "$v" "$cr_amd64" "$cr_arm64" "$wv_amd64" "$wv_arm64" <<'PY'
import re, sys
from pathlib import Path

root, repo, tag, version, ca, cr, wa, wr = sys.argv[1:9]
root = Path(root)

v = (root / "versions/16.yaml").read_text()
v = re.sub(r"(?m)^# Chromium and its WebView from .*\n", f"# Chromium and its WebView from github.com/{repo}.\n", v)
v, n = re.subn(
    r"(?s)chromium:\n(?:  release: .*?\n)?  version: .*?\n  sha256:\n    amd64: [0-9a-f]+\n    arm64: [0-9a-f]+\n  webview-sha256:\n    amd64: [0-9a-f]+\n    arm64: [0-9a-f]+\n",
    f"chromium:\n  release: {tag}\n  version: {version}\n  sha256:\n    amd64: {ca}\n    arm64: {cr}\n  webview-sha256:\n    amd64: {wa}\n    arm64: {wr}\n",
    v,
    count=1,
)
if n != 1:
    sys.exit("versions/16.yaml: chromium block not found")
(root / "versions/16.yaml").write_text(v)

f = (root / "build/chromium/fetch.sh").read_text()
f = re.sub(r"REPO=\$\{CHROMIUM_REPO:-[^}]+\}", f"REPO=${{CHROMIUM_REPO:-{repo}}}", f)
(root / "build/chromium/fetch.sh").write_text(f)

n = (root / "NOTICE").read_text()
n = re.sub(
    r"- Chromium and its WebView, built by [^\n]+\n  \(https://github\.com/[^)]+\) from [^\n]+\n  [^\n]+:",
    f"- Chromium and its WebView, built by {repo}\n  (https://github.com/{repo}) from Chromium sources with\n  Popcan's patches:",
    n,
)
(root / "NOTICE").write_text(n)

a = (root / "AGENTS.md").read_text()
a = re.sub(r"[A-Za-z0-9_.-]+/chromium-builds", repo, a)
(root / "AGENTS.md").write_text(a)
PY

echo "bumped $repo to release $tag, Chromium $v (cert $cert)"
