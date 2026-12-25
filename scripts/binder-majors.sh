#!/bin/sh
# The device majors of the kernel's binder driver, one per line: "binder" up to Linux 7.3, "rust_binder" since 7.4.
set -eu
majors=$(awk '$2 == "binder" || $2 == "rust_binder" {print $1}' "${1:-/proc/devices}")
if [ -z "$majors" ]; then
  echo "the host kernel has no binder driver (modprobe binder_linux devices=binder,hwbinder,vndbinder; rust_binder since Linux 7.4)" >&2
  exit 1
fi
printf '%s\n' "$majors"
