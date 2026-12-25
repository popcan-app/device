#!/bin/sh
# Usage: go-licenses.sh list | check | collect <dir>
# list: the modules linked into the image's Go commands, as "module version"
# check: fails when THIRD-PARTY-GO or NOTICE disagree with list
# collect: check, then copies each module's licence files and Go's into <dir>
set -eu
cd "$(dirname "$0")/.."
cmds="./cmd/popcan-init ./cmd/popcan-net ./cmd/popcan-data ./cmd/popcan-web ./cmd/popcan-storage"

modules() {
  for a in amd64 arm64; do
    GOOS=linux GOARCH=$a CGO_ENABLED=0 go list -mod=readonly -deps \
      -f '{{with .Module}}{{if .Version}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' $cmds
  done | sort -u
}

check() {
  modules | cut -d' ' -f1,2 > "$1"
  if ! diff -u THIRD-PARTY-GO "$1"; then
    echo "THIRD-PARTY-GO is stale: run 'scripts/go-licenses.sh list > THIRD-PARTY-GO' and update NOTICE" >&2
    exit 1
  fi
  while read -r m _; do
    tr -s ' \n' '  ' < NOTICE | grep -qF "${m#github.com/}" || { echo "NOTICE does not name $m" >&2; exit 1; }
  done < "$1"
}

case "${1:-}" in
  list) modules | cut -d' ' -f1,2 ;;
  check)
    t=$(mktemp); trap 'rm -f "$t"' EXIT
    check "$t" ;;
  collect)
    out=$2; t=$(mktemp); trap 'rm -f "$t"' EXIT
    check "$t"
    modules | while read -r m v d; do
      dest="$out/$m@$v"; mkdir -p "$dest"
      find "$d" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -name PATENTS \) -exec cp {} "$dest/" \;
      [ -n "$(ls -A "$dest")" ] || { echo "$m@$v has no licence file" >&2; exit 1; }
    done
    g="$out/go@$(go env GOVERSION)"; mkdir -p "$g"
    cp "$(go env GOROOT)/LICENSE" "$(go env GOROOT)/PATENTS" "$g/" ;;
  *) echo "usage: $0 list | check | collect <dir>" >&2; exit 2 ;;
esac
