#!/bin/sh
# Drops the triggers that start Android's tracing, profiling and kernel-log daemons, and the waits for them:
# services.sh <dir with the stock rc files> <output dir>.
set -eu
in=$1 out=$2
drop=$(mktemp -d)
trap 'rm -rf "$drop"' EXIT
while IFS='|' read -r f line; do
  grep -Fxq -- "$line" "$in/$f"
  printf '%s\n' "$line" >> "$drop/$f"
done <<'LINES'
perfetto.rc|    start traced
perfetto.rc|    start traced_probes
perfetto.rc|    start traced_relay
perfetto.rc|    wait_for_prop sys.trace.traced_started 1
perfetto.rc|    start perfetto_trace_on_boot
perfetto.rc|    start perfetto_persistent_sysui_tracing_for_bugreport
traced_perf.rc|    start traced_perf
heapprofd.rc|    start heapprofd
dmesgd.rc|    start dmesgd
profcollectd.rc|    start profcollectd
profcollectd.rc|    exec_background - root shell -- /system/bin/profcollectctl reset
llkd.rc|    start llkd-${ro.debuggable:-0}
LINES
for f in perfetto.rc traced_perf.rc heapprofd.rc dmesgd.rc profcollectd.rc llkd.rc; do
  grep -Fxv -f "$drop/$f" "$in/$f" > "$out/$f"
  if grep -Eq '^[[:space:]]*(start|restart|exec_start|exec_background|wait_for_prop) ' "$out/$f"; then exit 1; fi
done
