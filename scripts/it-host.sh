#!/usr/bin/env bash
# Runs on the Docker host for scripts/it.sh. prepare: builds the probe app and the installer
# fixtures (and the image when IMAGE is empty) into IT_WORK. run: boots the device the way
# scripts/boot.sh does on an internal management network plus an uplink, starts a peer on the
# management network (and, as a far host behind the uplink, on the uplink), runs the suite from a sidecar sharing the device's network namespace,
# counting what every app uid sends from the first second of a boot (phase count),
# does in the phone what a test asks for through the fifo /hand/ask and only the phone's root can (remove a user, kill an app, bring a task to the front, have Chromium ask an encrypted DNS of its own),
# checks that the node's sysrq and kernel settings are out of Android's reach, that Android's freezer is off and that a phone whose guard fails ends,
# stops the device cleanly (exit code 0 within the 30 s Popcan gives it, after which Docker kills it with 137) and starts it for the restart and again
# phases, and removes every container, network and volume
# it made (IT_KEEP=1 keeps them). The device's log of every boot stays in IT_WORK/logcat.txt.
# IT_PREBUILT=1 reuses the probe and fixtures already in IT_WORK/assets; IT_BOOT_TIMEOUT (a Go duration, 3m by default) bounds the wait for the device.
# "prepare network" also fetches an older release of an app signed as on Google Play.
set -euo pipefail
cd "$(dirname "$0")/.."

arch=${IT_ARCH:?}
name=${IT_NAME:-popcan-it}
work=${IT_WORK:-/tmp/$name}
image=${IMAGE:-$name-device:16}
cache=type=registry,ref=ghcr.io/popcan-app/device:cache-16-$arch
peer_port=7400
browser=$(sed -n '/^chromium:$/,/^$/s/^  release: //p' versions/16.yaml)

prepare() {
  mkdir -p "$work/assets"
  for target in probe fixtures; do
    [ -z "${IT_PREBUILT:-}" ] || break
    out=$work/assets
    [ "$target" = probe ] || out=$work/assets/fixtures
    docker buildx build --platform "linux/$arch" --cache-from "$cache" --target "$target" -o "$out" .
  done
  if [ "${1:-}" = network ]; then
    curl -fsSL --max-filesize 20000000 -o "$work/assets/older.apk" https://github.com/beemdevelopment/Aegis/releases/download/v3.4.2/aegis-v3.4.2.apk
    echo "5b9d496d21c5938bdd733b01583516d27cd556db0749357f58baa648ef8ef804  $work/assets/older.apk" | sha256sum -c -
  fi
  cp apps/probe/res/values/strings.xml "$work/assets/probe-strings.xml"
  chmod -R a+rX "$work/assets"
  if [ -z "${IMAGE:-}" ]; then
    # shellcheck disable=SC2086
    docker buildx build --platform "linux/$arch" ${IT_PINS:-} --cache-from "$cache" --load -t "$image" .
  elif ! docker image inspect "$image" >/dev/null 2>&1; then
    docker pull --platform "linux/$arch" "$image"
  fi
}

recorder=
hand=
record() {
  while docker inspect "$name-device" >/dev/null 2>&1; do
    docker exec "$name-device" /system/bin/logcat -b all -v threadtime -v uid -v UTC 2>/dev/null || true
    sleep 1
  done > "$work/logcat.txt" &
  recorder=$!
}

serve_hand() {
  rm -rf "$work/hand" && mkdir -p "$work/hand"
  mkfifo "$work/hand/ask"
  chmod 755 "$work/hand"
  chmod 666 "$work/hand/ask"
  while read -r what arg; do
    # shellcheck disable=SC2016
    case $what:$arg in
      remove-user:[1-9]*) set -- pm remove-user "$arg" ;;
      kill:org.chromium.chrome) set -- sh -c 'kill -9 $(pidof org.chromium.chrome)' ;;
      show:[1-9]*) set -- am start --task "$arg" -f 0x10000000 -n org.chromium.chrome/org.chromium.chrome.browser.ChromeTabbedActivity ;;
      own-dns:[0-9]*) set -- sh -c 'am force-stop --user $0 org.chromium.chrome; f="/data/user/$0/org.chromium.chrome/app_chrome/Local State"
        was=$(sed "s/\"dns_over_https\":{[^{}]*},\{0,1\}//" "$f") && [ -n "$was" ] &&
          printf %s "{\"dns_over_https\":{\"mode\":\"secure\",\"templates\":\"https://127.0.0.1:1/dns-query\"},${was#?}" > "$f"' "$arg" ;;
      *) echo "it: no hand for $what $arg"; continue ;;
    esac
    echo "it: hand: $what $arg: $(docker exec "$name-device" "/system/bin/$1" "${@:2}" </dev/null 2>&1 || true)"
  done <> "$work/hand/ask" &
  hand=$!
}

cleanup() {
  [ -z "$hand" ] || kill "$hand" 2>/dev/null || true
  [ -z "$recorder" ] || kill "$recorder" 2>/dev/null || true
  [ -z "${IT_KEEP:-}" ] || return 0
  docker rm -f "$name-sidecar" "$name-device" "$name-peer" "$name-unguarded" >/dev/null 2>&1 || true
  docker network rm "$name-mgmt" "$name-uplink" >/dev/null 2>&1 || true
  docker volume rm "$name-device-data" "$name-unguarded-data" >/dev/null 2>&1 || true
  docker image rm "$name-sidecar" >/dev/null 2>&1 || true
}

suite() {
  docker rm -f "$name-sidecar" >/dev/null 2>&1 || true
  docker run --rm --name "$name-sidecar" --network "container:$name-device" \
    --cap-drop ALL --cap-add NET_ADMIN --cap-add NET_RAW \
    -e IT_ASSETS=/assets -e IT_PEER="$peer" -e IT_FAR="$far" -e IT_PHASE="$1" -e IT_BROWSER="$browser" -e IT_BOOT_TIMEOUT="${IT_BOOT_TIMEOUT:-}" \
    -v "$work/assets:/assets:ro" -v "$work/hand:/hand" "$name-sidecar" -test.v -test.timeout 40m "${@:2}"
}

bounce() {
  local began=$SECONDS code
  docker stop "$name-device" >/dev/null
  code=$(docker inspect -f '{{.State.ExitCode}}' "$name-device")
  echo "it: stopped in $((SECONDS - began)) s, exit code $code"
  docker start "$name-device" >/dev/null
  [ "$code" = 0 ]
}

guarded() {
  # shellcheck disable=SC2016
  docker exec "$name-device" /system/bin/sh -c '
    [ /proc/sysrq-trigger -ef /dev/.popcan-sysctl/sysrq-trigger ] || { echo "it: the sysrq trigger of the node is open"; exit 1; }
    for f in kernel/core_pattern kernel/core_pipe_limit kernel/panic kernel/panic_on_oops fs/suid_dumpable fs/file-max vm/drop_caches vm/overcommit_memory; do
      [ -e "/proc/sys/$f" ] || { echo "it: no /proc/sys/$f"; exit 1; }
      if (: >> "/proc/sys/$f") 2>/dev/null; then echo "it: root in the phone can write /proc/sys/$f"; exit 1; fi
    done
    if grep -q " /sys/kernel/debug " /proc/1/mountinfo; then echo "it: the debugfs of the node is mounted"; exit 1; fi
    for p in /proc/[0-9]*; do
      for f in sys/kernel/core_pattern irq bus fs scsi acpi; do
        if [ -w "$p/root/proc/$f" ]; then echo "it: $(tr "\0" " " < "$p/cmdline") can write /proc/$f"; exit 1; fi
      done
    done
    n=$(grep "^Seccomp_filters:" /proc/1/status | tr -dc 0-9)
    [ "${n:-3}" -ge 3 ] || { echo "it: init has $n seccomp filters"; exit 1; }'
}

unfrozen() {
  # shellcheck disable=SC2016
  docker exec "$name-device" /system/bin/sh -c '
    [ "$(settings get global cached_apps_freezer)" = disabled ] || { echo "it: the setting of the cached apps freezer is not disabled"; exit 1; }
    dumpsys activity | grep "^ *use_freezer=false" >/dev/null || { echo "it: the activity manager uses its freezer"; exit 1; }'
}

unguarded() {
  local state=
  IMAGE=$image NAME=$name-unguarded DOCKER_ARGS="-v /dev/null:/dev/.popcan-sysctl" bash scripts/boot.sh >/dev/null
  for _ in $(seq 60); do
    state=$(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' "$name-unguarded")
    [ "${state% *}" = running ] || break
    sleep 1
  done
  docker logs "$name-unguarded" 2>&1 | grep 'popcan-init' || true
  docker rm -f "$name-unguarded" >/dev/null
  docker volume rm "$name-unguarded-data" >/dev/null
  echo "it: a phone whose guard failed is: $state"
  [ "$state" = "exited 137" ]
}

run() {
  [ -z "${IT_SHARD:-}" ] || shard=$(bash scripts/it-shard.sh args "$IT_SHARD")
  cleanup
  trap cleanup EXIT
  ctx=$work/sidecar
  rm -rf "$ctx" && mkdir -p "$ctx"
  cp "${IT_TEST:?}" "$ctx/it.test"
  printf 'FROM scratch\nCOPY it.test /it.test\nENTRYPOINT ["/it.test"]\n' > "$ctx/Dockerfile"
  docker build -q -t "$name-sidecar" "$ctx" >/dev/null

  docker network create --internal "$name-mgmt" >/dev/null
  docker network create "$name-uplink" >/dev/null
  docker create --name "$name-peer" --network "$name-mgmt" --cap-add NET_ADMIN -e IT_PEER_LISTEN=":$peer_port" "$name-sidecar" >/dev/null
  docker network connect "$name-uplink" "$name-peer"
  docker start "$name-peer" >/dev/null
  far=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$name-uplink\").IPAddress}}" "$name-peer")
  peer=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$name-mgmt\").IPAddress}}:$peer_port" "$name-peer")

  IMAGE=$image NAME=$name-device MGMT_NETWORK=$name-mgmt UPLINK_NETWORK=$name-uplink \
    bash scripts/boot.sh >/dev/null
  record
  serve_hand
  suite count >/dev/null
  run_args=()
  whole=1
  if [ -n "${IT_RUN:-}" ]; then
    run_args=(-test.run "$IT_RUN")
    whole=
  elif [ -n "${IT_SHARD:-}" ]; then
    read -r -a run_args <<<"$shard"
    [ "$IT_SHARD" = rest ] || whole=
  fi
  status=0
  suite "" "${run_args[@]}" || status=$?
  if [ -n "$whole" ]; then
    guarded || status=1
    unfrozen || status=1
    suite stop -test.run '^TestStop' || status=$?
    bounce || status=1
    suite count >/dev/null
    suite restart -test.run '^TestRestart|^TestHello$' || status=$?
    bounce || status=1
    suite again -test.run '^TestAgain|^TestHello$' || status=$?
    guarded || status=1
    docker stop "$name-device" >/dev/null
    unguarded || status=1
  fi
  return $status
}

case ${1:-} in
  prepare) prepare "${2:-}" ;;
  run) run ;;
  *) echo "usage: $0 prepare [network]|run" >&2; exit 2 ;;
esac
