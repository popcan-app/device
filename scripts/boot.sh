#!/usr/bin/env bash
# Boots the image the way Popcan's Docker provider runs it, without --privileged:
# every capability dropped but Android's list, the loop and binder device cgroup rules, a
# private cgroup namespace and a fresh /data volume. Extra arguments go to /init after
# the image's own boot arguments (popcan.model=..., androidboot.redroid_width=...).
# MGMT_NETWORK creates the container on that (internal) network and connects UPLINK_NETWORK
# (default bridge) before the start, as Popcan's provider does with its sidecar network.
# DOCKER_ARGS (split at spaces) are more arguments for docker create.
set -euo pipefail

image=${IMAGE:-popcan-device:16}
name=${NAME:-popcan-device}
seccomp=${SECCOMP:-}
mgmt=${MGMT_NETWORK:-}

majors=$(sh "$(dirname "$0")/binder-majors.sh")

caps=(CHOWN DAC_OVERRIDE DAC_READ_SEARCH FOWNER FSETID KILL SETGID SETUID SETPCAP NET_BIND_SERVICE NET_ADMIN NET_RAW
  IPC_LOCK SYS_CHROOT SYS_PTRACE SYS_ADMIN SYS_BOOT SYS_NICE SYS_RESOURCE WAKE_ALARM BLOCK_SUSPEND BPF MKNOD)
args=(--cap-drop ALL)
for c in "${caps[@]}"; do args+=(--cap-add "$c"); done
args+=(--security-opt apparmor=unconfined)
[ -z "$seccomp" ] || args+=(--security-opt "seccomp=$seccomp")
for d in /dev/fuse /dev/net/tun /dev/loop-control; do args+=(--device "$d:$d:rwm"); done
args+=(--device /dev/null:/dev/kmsg:rwm)
[ ! -e /dev/dma_heap/system ] || args+=(--device /dev/dma_heap/system:/dev/dma_heap/system:rwm)
args+=(--device-cgroup-rule 'b 7:* rwm')
for major in $majors; do args+=(--device-cgroup-rule "c $major:* rwm"); done
args+=(--cgroupns private --stop-timeout 30 -v "$name-data:/data")
while IFS= read -r e; do args+=(-e "$e"); done < <(compgen -e | grep '^POPCAN_' || true)

read -ra extra <<< "${DOCKER_ARGS:-}"
args+=("${extra[@]}")

docker rm -f "$name" >/dev/null 2>&1 || true
[ -z "$mgmt" ] || args+=(--network "$mgmt")
docker create --name "$name" "${args[@]}" "$image" \
  qemu=1 androidboot.hardware=redroid androidboot.redroid_gpu_mode=guest androidboot.use_memfd=true \
  androidboot.redroid_width=1080 androidboot.redroid_height=2400 androidboot.redroid_dpi=420 androidboot.redroid_fps=30 "$@"
uplink=${UPLINK_NETWORK:-}
if [ -z "$uplink" ]; then
  if docker network inspect bridge >/dev/null 2>&1; then
    uplink=bridge
  else
    uplink=podman
  fi
fi
[ -z "$mgmt" ] || docker network connect "$uplink" "$name"
docker start "$name"
