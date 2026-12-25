#!/usr/bin/env bash
# make it: builds the integration suite (go test -c -tags it) for the Docker host's
# architecture and runs scripts/it-host.sh there. IT_HOST is lima (the instance limactl
# picks: $LIMA_INSTANCE or default), lima:<vm>, or local (this machine runs Docker with
# binder). On a Lima VM the boot waits for the lock directory IT_LOCK (default
# /tmp/popcan-lima-boot.lock), so a shared VM boots one Android container at a time.
# IMAGE picks an image to test; without it the host builds one from this tree.
# IT_SHARD runs one part of the suite (scripts/it-shard.sh list), IT_RUN some tests.
# "it.sh network" (make network) runs the tests that talk to Google Play instead.
set -euo pipefail
cd "$(dirname "$0")/.."

suite=${1:-}
case $suite in
  '') tags=it ;;
  network) tags=it,network IT_RUN=${IT_RUN:-^TestPlay} ;;
  *) echo "usage: $0 [network]" >&2; exit 2 ;;
esac

host=${IT_HOST:-lima}
lock=${IT_LOCK-}
[ -n "${IT_LOCK+x}" ] || [ "$host" = local ] || lock=/tmp/popcan-lima-boot.lock
case $host in
  lima) vm=${LIMA_INSTANCE:-default}; on() { limactl shell --workdir "$PWD" "$vm" -- "$@"; } ;;
  lima:*) vm=${host#lima:}; on() { limactl shell --workdir "$PWD" "$vm" -- "$@"; } ;;
  local) on() { "$@"; } ;;
  *) echo "it: IT_HOST is lima, lima:<vm> or local, not $host" >&2; exit 2 ;;
esac

case $(on uname -m) in
  aarch64 | arm64) arch=arm64 ;;
  x86_64 | amd64) arch=amd64 ;;
  *) echo "it: unsupported host architecture" >&2; exit 2 ;;
esac

mkdir -p bin/it
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go test -c -tags $tags -o bin/it/it.test ./it
pins=
[ -n "${IMAGE:-}" ] || pins=$(go run ./cmd/pins versions/16.yaml | sed 's/^/--build-arg /' | tr '\n' ' ')

env=(IT_ARCH="$arch" IT_TEST="$PWD/bin/it/it.test" IT_NAME="${IT_NAME:-popcan-it}" IT_WORK="${IT_WORK:-}"
  IMAGE="${IMAGE:-}" IT_PINS="$pins" IT_RUN="${IT_RUN:-}" IT_SHARD="${IT_SHARD:-}" IT_KEEP="${IT_KEEP:-}" IT_PREBUILT="${IT_PREBUILT:-}"
  IT_BOOT_TIMEOUT="${IT_BOOT_TIMEOUT:-}" SECCOMP="${SECCOMP:-}")
on env "${env[@]}" bash scripts/it-host.sh prepare $suite

locked=
release() { [ -z "$locked" ] || rmdir "$lock" 2>/dev/null || true; }
trap release EXIT
if [ -n "$lock" ]; then
  until mkdir "$lock" 2>/dev/null; do echo "it: waiting for $lock" >&2; sleep 20; done
  locked=1
fi
on env "${env[@]}" bash scripts/it-host.sh run
