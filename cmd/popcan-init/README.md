# popcan-init

The image's entrypoint (`/popcan-init`), run as root before Android's `/init`.

It guarantees, in this order, before it execs `/init`:

1. The device identity is valid or the container stops: every `POPCAN_<KEY>` variable and `popcan.<key>=` argument names a known setting, values carry no line break, codenames match `[A-Za-z0-9._-]+`, MACs `aa:bb:cc:dd:ee:ff`. Arguments win over variables.
2. It runs in a child cgroup with its own cgroup namespace and a writable cgroup2 mount, so Android's init can create process groups.
3. The node's kernel settings are out of Android's reach. Init mounts a procfs of its own, so a `--guard` child counts the mounts on `/proc`, says over a pipe that it is ready, and only then does popcan-init go on to `/init` (DECISIONS 145). The child waits for one more mount and makes `/proc/sys` (`core_pattern` and everything else outside `/proc/sys/net`), `/proc/irq`, `/proc/bus`, `/proc/fs`, `/proc/scsi` and `/proc/acpi` read-only in it; `/sys` is read-only and the image's init files mount no debugfs. The sysctls Android must be able to write are covered by plain files, and only `kptr_restrict`, `mmap_rnd_bits` and `mmap_rnd_compat_bits` stay real: init aborts unless it can raise them. `/proc/sysrq-trigger` is covered first: a shutdown that runs late makes init write to it to kill every process, remount every filesystem read-only or crash the kernel, all of them the node's (DECISIONS 120). This protects the node from Android's services; it is not a wall against a broken-in Android. When the guard can't cover one of them, or init's mount doesn't come within 2 minutes, it says so on stderr and kills Android's init, which ends the container with code 137 (DECISIONS 121).
4. `/dev/loop0..511` exist.
5. `POPCAN_CA_CERTS`, when set, holds only valid CA certificates (at most 32), each written to `/dev/.popcan-ca/<subject_hash_old>.<n>` for the `popcan-cacerts` boot script.
6. When the image's packages aren't those of the last boot (paths, sizes and times, kept in `/data/.popcan-packages`), Android's cache of parsed manifests (`/data/system/package_cache`) is removed, so an image upgrade on existing data never runs with the older image's manifests (DECISIONS 94).
7. App uids can't reach the device's listener ports or the container's own network: `/vendor/bin/popcan-net -guard` records the interfaces the container runtime created (every one present before Android starts, with their subnets and the runtime's resolvers) in `/dev/.popcan-guard.json` and applies the nf_tables table `inet popcan_guard`, before any app can exist (see [popcan-net](../popcan-net/README.md#app-isolation)). If the kernel refuses it, the container stops.
8. The identity's `ro.*` properties are appended to a copy of `/system/product/etc/build.prop` under `/dev/.popcan-identity` and the copy is bound over the original for this boot; the image is unchanged.
9. When it runs under an AppArmor profile named `<x>-init`, Android is confined to `<x>`.
10. A seccomp filter turns `prctl(PR_SET_DUMPABLE, 2)` into a successful no-op for all of Android, so a native stack dump (an ANR's, `debuggerd`) doesn't abort the process on hosts with `fs.suid_dumpable=2` (DECISIONS 76). If the kernel refuses the filter, the container stops.
11. A second filter refuses `swapoff(2)`, which init's shutdown calls on `/dev/block/zram0`, the node's, and three ioctls: the binder driver's `BINDER_FREEZE` and `BINDER_GET_FROZEN_INFO`, always (DECISIONS 147), and, when `/data` is on f2fs, the one that shuts that filesystem down. The ioctls are refused for 64-bit and 32-bit callers alike. Everything `/init` starts inherits the filter.
12. A third filter refuses new user namespaces: `unshare` and `clone` with `CLONE_NEWUSER` get `EPERM`, `clone3` gets `ENOSYS`, so libraries fall back to `clone`.
13. Android has no `CAP_SYS_BOOT`: without it init takes SIGTERM from the container runtime as a request to shut down and exits with code 0 at the end, also when Android restarts itself (DECISIONS 120).
14. `/init` gets the remaining arguments plus `androidboot.serialno` (the configured serial, else one kept in `/data/.popcan-serial`); `POPCAN_*` variables are removed from its environment, and `LD_PRELOAD` names `libpopcan_init.so`, with which init's property service refuses apps (DECISIONS 185).

Any failure before the exec stops the container with a message on stderr; it never boots Android half-configured. Linux only (`main_other.go` exits).

`seccomp_linux.go` is in `unsafe-allowlist.txt`: `seccomp(2)` takes a pointer to the filter program, and neither the standard library nor `x/sys/unix` wraps it. The file holds only the assembly into `sock_filter` and the syscall.
