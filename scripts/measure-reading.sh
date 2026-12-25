#!/usr/bin/env bash
# What reading the screen costs a phone that does nothing: CPU and memory of Android's system server and of Popcan's
# system app over a time. Run it on the Docker host once per position of Settings, Accessibility.
# usage: measure-reading.sh <container> [seconds]
set -euo pipefail
box=${1:?container} secs=${2:-300}

sample() {
  docker exec "$box" sh -c '
    for n in system_server app.popcan.device; do
      p=$(pidof "$n") || { echo "$n is not running" >&2; exit 1; }
      set -- $(sed "s/.*) //" "/proc/$p/stat")
      echo "$n $((${12} + ${13})) $(sed -n "s/^Pss: *\([0-9]*\).*/\1/p" "/proc/$p/smaps_rollup")"
    done'
}

before=$(sample)
sleep "$secs"
after=$(sample)
hz=$(getconf CLK_TCK)
paste -d ' ' <(printf '%s\n' "$before") <(printf '%s\n' "$after") |
  awk -v s="$secs" -v hz="$hz" '{ printf "%s: %.2f%% of one core, %.1f MiB\n", $1, ($5 - $2) * 100 / hz / s, $6 / 1024 }'
