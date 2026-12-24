#!/system/bin/sh
# A stop from outside (SIGTERM) starts init's shutdown without Android's own: apps and
# system services wouldn't be told to save. Runs that first, for at most 11 s.
[ "$(getprop sys.boot_completed)" = 1 ] || exit 0
[ -z "$(getprop sys.shutdown.requested)" ] || exit 0
timeout 11 logcat -T 1 -m 1 -e 'Performing low-level shutdown' -s ShutdownThread >/dev/null &
svc power shutdown &
wait %1
