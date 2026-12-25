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
part() {
  grep -E "$2" "${3:-$w/left}" > "$w/pick" || true
  take "$1"
}
comm -12 "$w/files" "$w/base-files" | cut -f1 > "$w/base"
part 07-boot-image '^system/framework/((arm64|x86_64)/)?boot[^/]*$'
part 08-services-jar '^system/framework/(services\.jar|oat/[^/]*/services\.[^/]*)$'
part 09-chromium '^system/product/app/Chromium/'
part 10-webview '^system/product/app/webview/'
part 11-services '^system/priv-app/(GmsCore|FakeStore|PopcanStore)/'
part 01-apex '^system/apex/com\.android\.[a-l]' "$w/base"
part 02-apex '^system/apex/' "$w/base"
part 03-libraries '^system/lib64/' "$w/base"
part 04-fonts '^system/(fonts|system_ext)/' "$w/base"
part 05-framework '^system/(framework|product)/' "$w/base"
part 06-base . "$w/base"
part 12-popcan .

list "$rootfs" -true '%P' > "$w/dirs"
list "$base" -true '%P' > "$w/base-dirs"
comm -12 "$w/dirs" "$w/base-dirs" >> "$w/06-base"
comm -23 "$w/dirs" "$w/base-dirs" >> "$w/12-popcan"

for l in 01-apex 02-apex 03-libraries 04-fonts 05-framework 06-base 07-boot-image 08-services-jar 09-chromium 10-webview 11-services 12-popcan; do
  mkdir -p "$out/$l"
  awk -F/ '{ p = ""; for (i = 1; i < NF; i++) { p = p (i > 1 ? "/" : "") $i; print p } print }' "$w/$l" | sort -u > "$w/names"
  tar -C "$rootfs" --xattrs --xattrs-include='*' --numeric-owner --no-recursion -cf - -T "$w/names" |
    tar -C "$out/$l" --xattrs --xattrs-include='*' --numeric-owner -xpf -
  if [ "${l%%-*}" -gt 6 ]; then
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
