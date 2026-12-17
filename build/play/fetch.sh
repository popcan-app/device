#!/bin/sh
# Usage: fetch.sh <url> <sha256> <package> <certificate sha256> <abi|none> <file>
# Downloads an APK and fails unless its checksum, package, single signer and
# native libraries (stored, only <abi>'s; none at all for "none") are as given.
set -eu
url=$1 sha=$2 package=$3 cert=$4 abi=$5 f=$6
mkdir -p "$(dirname "$f")"
curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo "$f" "$url"
echo "$sha  $f" | sha256sum -c -
[ "$(aapt2 dump packagename "$f")" = "$package" ] || { echo "fetch: $f is not $package" >&2; exit 1; }
certs=$(apksigner verify --print-certs "$f")
signers=$(printf '%s\n' "$certs" | sed -n 's/.*certificate SHA-256 digest: //p' | sort -u)
[ "$signers" = "$cert" ] || { echo "fetch: $f is signed by $signers, not $cert" >&2; exit 1; }
python3 -I - "$f" "$abi" <<'PY'
import sys, zipfile
apk, abi = sys.argv[1], sys.argv[2]
libs = [i for i in zipfile.ZipFile(apk).infolist() if i.filename.startswith("lib/")]
if abi == "none":
    sys.exit("native libraries in " + apk if libs else 0)
if not libs:
    sys.exit("no native libraries in " + apk)
for i in libs:
    if i.filename.split("/")[1] != abi:
        sys.exit(i.filename + " is not for " + abi)
    if i.compress_type != zipfile.ZIP_STORED:
        sys.exit(i.filename + " is compressed")
PY
chmod 644 "$f"
