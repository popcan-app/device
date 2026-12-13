#!/bin/sh
# Usage: check-licenses.sh <dir>
# <dir> holds the Dockerfile's licenses target. Fails when a Go module or an
# Alpine package in the image has no licence text, or NOTICE does not name it.
set -eu
d=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
fail=0
notice=$(tr -s ' \n' '  ' < NOTICE | tr '[:upper:]' '[:lower:]')

(cd "$d/go" && find . -type d -name '*@*' | sed 's|^\./||' | sort) > "$d/.go-dirs"
{ sed 's/ /@/' THIRD-PARTY-GO; ls "$d/go" | grep '^go@'; } | sort > "$d/.go-want"
diff -u "$d/.go-want" "$d/.go-dirs" || { echo "Go licence directories differ from THIRD-PARTY-GO" >&2; fail=1; }
while read -r m; do
  [ -n "$(find "$d/go/$m" -type f)" ] || { echo "no licence text for $m" >&2; fail=1; }
done < "$d/.go-dirs"
rm -f "$d/.go-dirs" "$d/.go-want"

if [ -f "$d/alpine/MANIFEST" ]; then
  n=0
  while read -r o v c; do
    case "$o" in '#'*|'') continue ;; esac
    printf '%s\n' "$c" | grep -qxE '[0-9a-f]{40}' || continue
    n=$((n + 1))
    [ -n "$(find "$d/alpine/$o-$v" -type f 2>/dev/null)" ] || { echo "no licence text for Alpine $o $v" >&2; fail=1; }
    printf '%s\n' "$notice" | grep -qw -- "$o" || { echo "NOTICE does not name Alpine $o" >&2; fail=1; }
  done < "$d/alpine/MANIFEST"
  [ "$n" -gt 0 ] || { echo "no Alpine packages in $d/alpine/MANIFEST" >&2; fail=1; }
fi
exit $fail
