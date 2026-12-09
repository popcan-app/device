#!/bin/sh
# Usage: alpine-sources.sh <list of copied files> <licence dir> <source dir>
# Finds the Alpine packages owning the copied files, then fetches and verifies
# their aports build directories and sources at the installed versions.
set -eu
files=$1 lic=$2 src=$3
branch=${ALPINE_BRANCH:-3.22-stable}
since=${ALPINE_BRANCH_SINCE:-2025-05-01}
export DISTFILES_MIRROR=${DISTFILES_MIRROR:-https://distfiles.alpinelinux.org/distfiles/v3.22}
w=$(mktemp -d)

apk list --installed > "$w/installed"
while read -r f; do
  p=$(apk info --who-owns "$(readlink -f "$f")" | sed -n 's/.* is owned by //p')
  [ -n "$p" ] || { echo "no package owns $f" >&2; exit 1; }
  o=$(awk -v p="$p" '$1 == p' "$w/installed" | sed -n 's/.* {\(.*\)} .*/\1/p')
  [ -n "$o" ] || { echo "no origin for $p" >&2; exit 1; }
  v=$(echo "$p" | sed -E 's/^.*-([^-]+-r[0-9]+)$/\1/')
  echo "$o $v ${p%-"$v"} $f"
done < "$files" | sort -u > "$w/owned"
cut -d' ' -f1,2 "$w/owned" | sort -u > "$w/origins"
[ "$(cut -d' ' -f1 "$w/origins" | uniq -d)" = "" ] || { echo "origin with two versions" >&2; exit 1; }

apk add --no-cache -q abuild git
ok=
for u in https://github.com/alpinelinux/aports.git https://gitlab.alpinelinux.org/alpine/aports.git; do
  rm -rf "$w/aports"
  git clone -q --filter=blob:none --no-checkout --single-branch --branch "$branch" --shallow-since="$since" "$u" "$w/aports" && { ok=1; break; }
done
[ -n "$ok" ] || { echo "aports: no mirror reachable" >&2; exit 1; }
A="git -C $w/aports"

mkdir -p "$lic" "$src"
{
  echo "# Alpine $(cat /etc/alpine-release), aports $branch"
  echo "# origin version aports-commit"
} > "$src/MANIFEST"
while read -r o v; do
  r=
  for d in main community; do
    [ -z "$($A ls-tree HEAD "$d/$o/APKBUILD")" ] || { r=$d; break; }
  done
  [ -n "$r" ] || { echo "$o: not in aports $branch" >&2; exit 1; }
  c=
  for h in $($A rev-parse HEAD) $($A log --format=%H HEAD -- "$r/$o"); do
    $A show "$h:$r/$o/APKBUILD" > "$w/APKBUILD" 2>/dev/null || continue
    got=$(set +eu; cd "$w" && . ./APKBUILD >/dev/null 2>&1; echo "$pkgver-r$pkgrel")
    [ "$got" = "$v" ] && { c=$h; break; }
  done
  [ -n "$c" ] || { echo "$o: no APKBUILD of $v in aports $branch" >&2; exit 1; }
  dir="$src/$o-$v"
  mkdir -p "$w/x"
  $A archive "$c" "$r/$o" | tar -x -C "$w/x"
  mv "$w/x/$r/$o" "$dir"
  rm -rf "$w/x"
  got=$(set +eu; cd "$dir" && . ./APKBUILD >/dev/null 2>&1; echo "$pkgver-r$pkgrel")
  [ "$got" = "$v" ] || { echo "$o: APKBUILD is $got, installed $v" >&2; exit 1; }
  (cd "$dir" && SRCDEST="$dir/distfiles" abuild -F -q fetch verify unpack)
  out="$lic/$o-$v"
  mkdir -p "$out"
  (cd "$dir/src" && find . -maxdepth 2 -type f \( -iname 'COPYING*' -o -iname 'LICEN[CS]E*' -o -iname 'COPYRIGHT*' -o -iname 'NOTICE*' \)) | sed 's|^\./||' | sort > "$w/lf"
  [ -s "$w/lf" ] || { echo "$o: no licence file in its sources" >&2; exit 1; }
  while read -r f; do
    mkdir -p "$out/$(dirname "$f")"
    cp "$dir/src/$f" "$out/$f"
    if grep -q 'README' "$dir/src/$f" && [ -f "$dir/src/$(dirname "$f")/README" ]; then
      cp "$dir/src/$(dirname "$f")/README" "$out/$(dirname "$f")/README"
    fi
  done < "$w/lf"
  rm -rf "$dir/src" "$dir/pkg"
  echo "$o $v $c" >> "$src/MANIFEST"
done < "$w/origins"
{
  echo "# package version origin file"
  awk '{print $3, $2, $1, $4}' "$w/owned"
} >> "$src/MANIFEST"
rm -rf "$w"
