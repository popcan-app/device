# popcan-init

The image's entrypoint (`/popcan-init`), run as root before Android's `/init`.

It guarantees, in this order, before it execs `/init`:

1. The device identity is valid or the container stops: every `POPCAN_<KEY>` variable and `popcan.<key>=` argument names a known setting, values carry no line break, codenames match `[A-Za-z0-9._-]+`, MACs `aa:bb:cc:dd:ee:ff`. Arguments win over variables.
2. It runs in a child cgroup with its own cgroup namespace and a writable cgroup2 mount, so Android's init can create process groups.
3. The node's sysctls Android writes outside `/proc/sys/net` are covered by plain files (a `--guard` child waits for init's own procfs mount and binds them, `/proc/sysrq-trigger` first), so nothing reaches the host kernel; `kptr_restrict` and `mmap_rnd_bits` stay real. `/proc/sysrq-trigger` is covered the same way: a shutdown that runs late makes init write to it to kill every process, remount every filesystem read-only or crash the kernel, all of them the node's (DECISIONS 120). When the guard can't cover one of them, or init's mount doesn't come within 2 minutes, it says so on stderr and kills Android's init, which ends the container with code 137 (DECISIONS 121).
4. `/dev/loop0..511` exist.
5. `POPCAN_CA_CERTS`, when set, holds only valid CA certificates (at most 32), each written to `/dev/.popcan-ca/<subject_hash_old>.<n>` for the `popcan-cacerts` boot script.
6. System packages the system app staged in its store (`state.json` and files owned by its uid, sizes and SHA-256 as recorded) are mounted read-only as `user-<id>` directories in a copy of `/system/priv-app` under `/dev/.popcan-system-packages`, bound over the original; those marked for removal (and a staged copy of microG, its Play Store stand-in or Popcan Store, which are part of the image now) are deleted with Android's caches for them, and `boot.json` there tells the system app what was mounted. `POPCAN_SYSTEM_PACKAGES=off` boots without reading the store at all, so a damaged one can't stop that boot; without it a damaged store stops the container and the message names the variable (`syspkg_it_test.go`, `-tags it`, as root in a throwaway Linux container).
   Before that, when the image's packages aren't those of the last boot (paths, sizes and times, kept in `/data/.popcan-packages`), Android's cache of parsed manifests (`/data/system/package_cache`) is removed, so an image upgrade on existing data never runs with the older image's manifests (DECISIONS 94).
7. App uids can't reach adbd, the device's listener ports or the container's own network: `/vendor/bin/popcan-net -guard` records the interfaces the container runtime created (every one present before Android starts, with their subnets and the runtime's resolvers) in `/dev/.popcan-guard.json` and applies the nf_tables table `inet popcan_guard`, before any app can exist (see [popcan-net](../popcan-net/README.md#app-isolation)). If the kernel refuses it, the container stops.
8. The identity's `ro.*` properties are appended to a copy of `/system/product/etc/build.prop` under `/dev/.popcan-identity` and the copy is bound over the original for this boot; the image is unchanged.
9. When it runs under an AppArmor profile named `<x>-init`, Android is confined to `<x>`.
10. A seccomp filter turns `prctl(PR_SET_DUMPABLE, 2)` into a successful no-op for all of Android, so a native stack dump (an ANR's, `debuggerd`) doesn't abort the process on hosts with `fs.suid_dumpable=2` (DECISIONS 76). If the kernel refuses the filter, the container stops.
11. A second filter refuses `swapoff(2)`, which init's shutdown calls on `/dev/block/zram0`, the node's, and, when `/data` is on f2fs, the ioctl that shuts that filesystem down.
12. Android has no `CAP_SYS_BOOT`: without it init takes SIGTERM from the container runtime as a request to shut down and exits with code 0 at the end, also when Android restarts itself (DECISIONS 120).
13. `/init` gets the remaining arguments plus `androidboot.serialno` (the configured serial, else one kept in `/data/.popcan-serial`); `POPCAN_*` variables are removed from its environment.

Any failure before the exec stops the container with a message on stderr; it never boots Android half-configured. Linux only (`main_other.go` exits).

`seccomp_linux.go` is in `unsafe-allowlist.txt`: `seccomp(2)` takes a pointer to the filter program, and neither the standard library nor `x/sys/unix` wraps it. The file holds only the assembly into `sock_filter` and the syscall.
