#!/bin/sh
# Divides the finished root file system into the image's layers, the ones that change least first:
# split.sh <rootfs> <base image> <out>. A file only the build made gets a time from its content, so
# an unchanged layer keeps its digest and nobody downloads it again.
set -eu
rootfs=$1 base=$2 out=$3
export LC_ALL=C
w=$(mktemp -d)
trap 'rm -rf "$w"' EXIT

list() { (cd "$1" && find . -mindepth 1 "$2" -type d -printf "$3\n" | sort); }
list "$rootfs" -not '%P\t%y %s %T@ %l' > "$w/files"
list "$base" -not '%P\t%y %s %T@ %l' > "$w/base-files"
cut -f1 "$w/files" > "$w/left"

take() {
  sort "$w/pick" | comm -12 - "$w/left" > "$w/$1"
  comm -13 "$w/$1" "$w/left" > "$w/rest"
  mv "$w/rest" "$w/left"
  [ -s "$w/$1" ] || { echo "layers: nothing in $1" >&2; exit 1; }
}
grep -E '^system/framework/((arm64|x86_64)/)?boot[^/]*$' "$w/left" > "$w/pick" || true
take 2-boot-image
grep -E '^system/framework/(services\.jar|oat/[^/]*/services\.[^/]*)$' "$w/left" > "$w/pick" || true
take 3-framework
grep -E '^system/product/app/(Chromium|webview)/' "$w/left" > "$w/pick" || true
take 4-browser
grep -E '^system/priv-app/(GmsCore|FakeStore|PopcanStore)/' "$w/left" > "$w/pick" || true
take 5-services
comm -12 "$w/files" "$w/base-files" | cut -f1 > "$w/pick"
take 1-base
cp "$w/left" "$w/pick"
take 6-popcan

list "$rootfs" -true '%P' > "$w/dirs"
list "$base" -true '%P' > "$w/base-dirs"
comm -12 "$w/dirs" "$w/base-dirs" >> "$w/1-base"
comm -23 "$w/dirs" "$w/base-dirs" >> "$w/6-popcan"

for l in 1-base 2-boot-image 3-framework 4-browser 5-services 6-popcan; do
  mkdir -p "$out/$l"
  awk -F/ '{ p = ""; for (i = 1; i < NF; i++) { p = p (i > 1 ? "/" : "") $i; print p } print }' "$w/$l" | sort -u > "$w/names"
  tar -C "$rootfs" --xattrs --xattrs-include='*' --numeric-owner --no-recursion -cf - -T "$w/names" |
    tar -C "$out/$l" --xattrs --xattrs-include='*' --numeric-owner -xpf -
  if [ "$l" != 1-base ]; then
    (cd "$out/$l" && find . -type f -exec sha256sum {} +) | while read -r sum f; do
      touch -d "@$((1000000000 + 0x$(printf %.7s "$sum")))" "$out/$l/$f"
    done
    find "$out/$l" ! -type f ! -type d -exec touch -h -d @1000000000 {} +
  fi
  find "$out/$l" -type d -exec touch -d @1000000000 {} +
  echo "layers: $l $(du -sm "$out/$l" | cut -f1) MB, $(find "$out/$l" ! -type d | wc -l) files"
done

seen() { (cd "$1" && find . -mindepth 1 \( -type d -printf '%P %y %m %U %G\n' -o -printf '%P %y %m %U %G %s %l\n' \)); }
seen "$rootfs" | sort > "$w/want"
for l in "$out"/*; do seen "$l"; done | sort -u > "$w/have"
cmp "$w/want" "$w/have"
[ "$(cd "$rootfs" && find . ! -type d | wc -l)" = "$(cd "$out" && find . ! -type d | wc -l)" ]
