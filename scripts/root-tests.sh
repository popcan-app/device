#!/usr/bin/env bash
# The tests that need root and a real kernel: popcan-net's rules (TestKernel*, TestGuardKernel) and
# popcan-init's store of system packages (TestDamagedSystemStore). Each runs in a privileged container
# of its own that is removed afterwards, on a Linux Docker host. With a directory, it takes the
# test binaries in it instead of building them, for a host without Go.
set -euo pipefail
cd "$(dirname "$0")/.."

case $(uname -m) in
  aarch64 | arm64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) echo "root-tests: unsupported architecture" >&2; exit 2 ;;
esac

work=$(mktemp -d)
image=popcan-root-tests
trap 'rm -rf "$work"' EXIT
if [ $# -gt 0 ]; then
  cp "$1/popcan-net.test" "$1/popcan-init.test" "$work"
else
  for cmd in popcan-net popcan-init; do
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go test -c -tags it -o "$work/$cmd.test" "./cmd/$cmd"
  done
fi

{
  sed -n 's/^ARG DEBIAN_IMAGE=/FROM /p' Dockerfile
  echo 'RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends iproute2 mount nftables >/dev/null'
  echo 'COPY popcan-net.test popcan-init.test /'
} > "$work/Dockerfile"
docker build -q -t "$image" "$work" >/dev/null

in_container() { docker run --rm --privileged "$image" "$@"; }

failed=0
suite() {
  local tests name out
  tests=$(in_container "/$1.test" -test.list "$2")
  [ -n "$tests" ] || { echo "root-tests: no test matches $2 in $1" >&2; exit 1; }
  for name in $tests; do
    if out=$(in_container "/$1.test" -test.v -test.timeout 5m -test.run "^$name\$" 2>&1) && grep -q "^--- PASS: $name " <<<"$out"; then
      grep "^--- PASS" <<<"$out"
    else
      printf '%s\n' "$out"
      failed=1
    fi
  done
}

suite popcan-net '^(TestKernel|TestGuardKernel)'
suite popcan-init '^TestDamagedSystemStore$'
exit "$failed"
