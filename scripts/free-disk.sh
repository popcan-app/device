#!/usr/bin/env bash
# free-disk.sh <GB>: removes a GitHub runner's preinstalled tools when less than that is free.
# It takes 2 to 4 minutes, and most runners have the space.
set -euo pipefail
want=${1:?}
df -h /
[ "$(df --output=avail -BG / | tail -1 | tr -dc 0-9)" -lt "$want" ] || exit 0
sudo rm -rf /usr/local/lib/android /usr/share/dotnet /opt/ghc /usr/local/.ghcup /opt/hostedtoolcache /usr/share/swift /usr/local/share/powershell /usr/local/share/chromium
sudo docker image prune -af >/dev/null
df -h /
