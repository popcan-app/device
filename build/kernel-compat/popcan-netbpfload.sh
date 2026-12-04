export LD_PRELOAD=/system/lib64/libpopcan_uname.so
exec /apex/com.android.tethering/bin/netbpfload "$@"
