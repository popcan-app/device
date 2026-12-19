#!/bin/sh
# Drops the triggers that start Android's tracing, profiling and kernel-log daemons:
# services.sh <dir with the stock rc files> <output dir>.
set -eu
in=$1 out=$2
start='^    (start (traced|traced_probes|traced_relay|traced_perf|heapprofd|perfetto_trace_on_boot|perfetto_persistent_sysui_tracing_for_bugreport|dmesgd|profcollectd|llkd-\$\{ro\.debuggable:-0\})|exec_background - root shell -- /system/bin/profcollectctl reset)$'
for f in perfetto.rc traced_perf.rc heapprofd.rc dmesgd.rc profcollectd.rc llkd.rc; do
  grep -Eq "$start" "$in/$f"
  grep -Ev "$start" "$in/$f" > "$out/$f"
  if grep -Eq '^[[:space:]]*(start|restart|exec_start|exec_background) ' "$out/$f"; then exit 1; fi
done
