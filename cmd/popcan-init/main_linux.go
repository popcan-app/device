//go:build linux

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cgroupRoot = "/sys/fs/cgroup"
	procSys    = "/proc/sys"
	procSysNet = "/proc/sys/net"
	procFlags  = syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC
	// virtualBlock holds the loop devices' queue settings.
	virtualBlock = "/sys/devices/virtual/block"
)

// guarded are the node-wide sysctls Android's binaries write (the rc files'
// writes are removed at build time): netbpfload relaxes unprivileged BPF and
// exits, rebooting Android, when the write fails, so each gets a plain file
// bind-mounted over it that takes the write instead of the kernel.
var guarded = []string{
	"/proc/sys/kernel/unprivileged_bpf_disabled", "/proc/sys/kernel/modprobe", "/proc/sys/kernel/sysrq",
	"/proc/sys/kernel/hung_task_timeout_secs", "/proc/sys/kernel/hung_task_check_count", "/proc/sys/kernel/hung_task_warnings",
	"/proc/sys/kernel/sched_schedstats", "/proc/sys/kernel/perf_event_paranoid",
	"/proc/sys/vm/watermark_scale_factor", "/proc/sys/vm/watermark_boost_factor", "/proc/sys/vm/mmap_min_addr",
}

// realSysctls stay writable: init aborts unless it can raise them, and raising
// them only hardens the node.
var realSysctls = []string{
	"/proc/sys/kernel/kptr_restrict", "/proc/sys/vm/mmap_rnd_bits", "/proc/sys/vm/mmap_rnd_compat_bits",
}

// nodeProc are the other parts of /proc that reach the node's kernel.
var nodeProc = []string{"/proc/irq", "/proc/bus", "/proc/fs", "/proc/scsi", "/proc/acpi"}

const decoyDir = "/dev/.popcan-sysctl"

const initShim = "/system/lib64/libpopcan_init.so"

const sysrqTrigger = "/proc/sysrq-trigger"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--guard" {
		if err := guard(); err != nil {
			fmt.Fprintln(os.Stderr, "popcan-init guard:", err)
			if err := endAndroid(); err != nil {
				fmt.Fprintln(os.Stderr, "popcan-init guard: Android runs unguarded:", err)
			}
			os.Exit(1)
		}
		return
	}
	runtime.LockOSThread()
	vals, rest, err := identity(os.Environ(), os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init:", err)
		os.Exit(1)
	}
	cas, err := caCerts(os.Environ())
	if err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init:", err)
		os.Exit(1)
	}
	if err := isolateCgroup(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init:", err)
		os.Exit(1)
	}
	if err := protectSysctls(nil, nil); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init:", err)
		os.Exit(1)
	}
	ensureLoopDevices()
	if err := applyIdentity(vals); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: identity:", err)
		os.Exit(1)
	}
	if err := writeCACerts(cas); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: ca certificates:", err)
		os.Exit(1)
	}
	if err := dropStalePackageCache(packageRoots, packageCache, packageMark); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: package cache:", err)
		os.Exit(1)
	}
	if err := isolateApps(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: app isolation:", err)
		os.Exit(1)
	}
	if err := startGuard(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: start guard:", err)
		os.Exit(1)
	}
	if err := confineAndroid(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init:", err)
		os.Exit(1)
	}
	if err := allowDumpableRestore(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: dumpable filter:", err)
		os.Exit(1)
	}
	if err := protectHost("/data"); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: host filter:", err)
		os.Exit(1)
	}
	if err := refuseUserNamespaces(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: namespace filter:", err)
		os.Exit(1)
	}
	if err := dropReboot(); err != nil {
		fmt.Fprintln(os.Stderr, "popcan-init: CAP_SYS_BOOT:", err)
		os.Exit(1)
	}
	args := append(append([]string{"/init"}, rest...), serialArg(vals, "/data"))
	err = syscall.Exec("/init", args, androidEnv(os.Environ()))
	fmt.Fprintln(os.Stderr, "popcan-init: exec /init:", err)
	os.Exit(1)
}

func isolateCgroup() error {
	own, err := ownCgroup()
	if err != nil {
		return err
	}
	if own == "/" {
		if err := writableBlockQueues(); err != nil {
			return err
		}
		if err := mountCgroup(); err != nil {
			return err
		}
	}
	child := filepath.Join(cgroupRoot, own, "android")
	if err := os.Mkdir(child, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := os.WriteFile(filepath.Join(child, "cgroup.procs"), []byte("0"), 0); err != nil {
		return fmt.Errorf("move into %s: %w", child, err)
	}
	if err := syscall.Unshare(syscall.CLONE_NEWCGROUP); err != nil {
		return fmt.Errorf("unshare cgroup namespace: %w", err)
	}
	return mountCgroup()
}

// writableBlockQueues lets apexd tune its loop devices' queues in an
// unprivileged container: sysfs's superblock becomes writable, /sys itself
// stays a read-only mount and only a bind of the virtual block devices is
// writable.
func writableBlockQueues() error {
	steps := []struct {
		target string
		flags  uintptr
	}{
		{virtualBlock, syscall.MS_BIND},
		{"/sys", syscall.MS_REMOUNT | procFlags},
		{"/sys", syscall.MS_BIND | syscall.MS_REMOUNT | syscall.MS_RDONLY | procFlags},
		{virtualBlock, syscall.MS_BIND | syscall.MS_REMOUNT | procFlags},
	}
	for _, s := range steps {
		if err := syscall.Mount(s.target, s.target, "", s.flags, ""); err != nil {
			return fmt.Errorf("mount %s (flags %#x): %w", s.target, s.flags, err)
		}
	}
	return nil
}

func mountCgroup() error {
	if err := syscall.Unmount(cgroupRoot, syscall.MNT_DETACH); err != nil {
		return fmt.Errorf("unmount %s: %w", cgroupRoot, err)
	}
	if err := syscall.Mount("cgroup2", cgroupRoot, "cgroup2", 0, ""); err != nil {
		return fmt.Errorf("mount %s: %w", cgroupRoot, err)
	}
	return nil
}

// protectSysctls makes /proc/sys read-only except /proc/sys/net and the files
// in writable, and binds plain files over those in covered. Android's init
// mounts a fresh procfs over /proc, which hides these binds, so guard repeats
// them on top of that mount. Read-only comes last: init aborts when a write of
// its own fails in between.
func protectSysctls(writable, covered []string) error {
	if err := bindSelf(procSys, 0); err != nil {
		return err
	}
	if err := bindSelf(procSysNet, 0); err != nil {
		return err
	}
	for _, file := range writable {
		if err := bindSelf(file, 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, file := range covered {
		cur, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		decoy := filepath.Join(decoyDir, filepath.Base(file))
		if err := os.WriteFile(decoy, cur, 0o600); err != nil {
			return err
		}
		if err := syscall.Mount(decoy, file, "", syscall.MS_BIND, ""); err != nil {
			return fmt.Errorf("bind %s over %s: %w", decoy, file, err)
		}
	}
	return remount(procSys, syscall.MS_RDONLY)
}

func bindSelf(target string, access uintptr) error {
	if err := syscall.Mount(target, target, "", syscall.MS_BIND, ""); err != nil {
		return fmt.Errorf("bind %s: %w", target, err)
	}
	return remount(target, access)
}

func remount(target string, access uintptr) error {
	if err := syscall.Mount(target, target, "", syscall.MS_BIND|syscall.MS_REMOUNT|access|procFlags, ""); err != nil {
		return fmt.Errorf("remount %s: %w", target, err)
	}
	return nil
}

// startGuard returns once the guard has counted the mounts on /proc: nothing
// may start init before that.
func startGuard() error {
	watch := exec.Command("/proc/self/exe", "--guard")
	watch.Stderr = os.Stderr
	ready, err := watch.StdoutPipe()
	if err != nil {
		return err
	}
	if err := watch.Start(); err != nil {
		return err
	}
	return awaitReady(ready)
}

// guard waits for init's own procfs mount on /proc, makes what reaches the
// node's kernel read-only in it and binds the guarded sysctls' plain files on
// top; the mount namespaces init creates later copy these mounts.
func guard() error {
	mountinfo := func() (string, error) {
		b, err := os.ReadFile("/proc/self/mountinfo")
		return string(b), err
	}
	ready := func() error { return signalReady(os.Stdout) }
	if err := awaitProcMount(mountinfo, ready, clock{now: time.Now, sleep: time.Sleep}); err != nil {
		return err
	}
	if err := os.MkdirAll(decoyDir, 0o700); err != nil {
		return err
	}
	if err := coverSysrq(); err != nil {
		return err
	}
	if err := protectSysctls(realSysctls, guarded); err != nil {
		return err
	}
	for _, dir := range nodeProc {
		if err := bindSelf(dir, syscall.MS_RDONLY); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// endAndroid kills Android's init, and the container with it, once the guard
// exits. A signal from inside its own pid namespace never kills init, but the
// kernel's own SIGKILL for a tracer that is gone does.
func endAndroid() error {
	runtime.LockOSThread()
	_, _, errno := unix.Syscall6(unix.SYS_PTRACE, unix.PTRACE_SEIZE, 1, 0, unix.PTRACE_O_EXITKILL, 0, 0)
	if errno != 0 {
		return fmt.Errorf("ptrace: %w", errno)
	}
	return nil
}

// coverSysrq keeps the node's sysrq away from Android: a shutdown that runs
// late makes init kill every process, remount every filesystem read-only or
// crash the kernel through it, and system_server's watchdog dumps tasks.
func coverSysrq() error {
	decoy := filepath.Join(decoyDir, filepath.Base(sysrqTrigger))
	if err := os.WriteFile(decoy, nil, 0o200); err != nil {
		return err
	}
	if err := syscall.Mount(decoy, sysrqTrigger, "", syscall.MS_BIND, ""); err != nil {
		return fmt.Errorf("bind %s over %s: %w", decoy, sysrqTrigger, err)
	}
	return nil
}

// confineAndroid moves Android onto the AppArmor profile named like the
// container's without the -init suffix: the wrapper's profile lets it set up
// /sys and /proc, Android's own one doesn't. Kernels compiled with AppArmor
// disabled expose /proc/self/attr/apparmor/current but fail reads with EINVAL.
func confineAndroid() error {
	cur, err := os.ReadFile("/proc/self/attr/apparmor/current")
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.EINVAL) {
		return nil
	}
	if err != nil {
		return err
	}
	label, _, _ := strings.Cut(strings.TrimSpace(string(cur)), " ")
	android, ok := strings.CutSuffix(label, "-init")
	if !ok {
		return nil
	}
	if err := os.WriteFile("/proc/self/attr/apparmor/exec", []byte("exec "+android), 0); err != nil {
		return fmt.Errorf("apparmor profile %s for Android: %w", android, err)
	}
	return nil
}

func ownCgroup() (string, error) {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			return path, nil
		}
	}
	return "", errors.New("no cgroup v2 entry in /proc/self/cgroup")
}

// ensureLoopDevices creates /dev/loop0..511 when the container runtime did not
// pre-create them (Docker without an NRI plugin on hosts with lazy loop nodes).
// Inside a container's private network namespace ueventd does not receive kernel
// uevents when apexd allocates loop devices via /dev/loop-control.
func ensureLoopDevices() {
	if _, err := os.Stat("/dev/loop0"); err == nil {
		return
	}
	oldMask := syscall.Umask(0)
	defer syscall.Umask(oldMask)
	for i := range uint32(512) {
		dev := int((i & 0xff) | (7 << 8) | ((i & ^uint32(0xff)) << 12))
		err := syscall.Mknod(fmt.Sprintf("/dev/loop%d", i), syscall.S_IFBLK|0o660, dev)
		if err != nil && !errors.Is(err, syscall.EEXIST) {
			return
		}
	}
}

func androidEnv(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if !strings.HasPrefix(e, "POPCAN_") && !strings.HasPrefix(e, "LD_PRELOAD=") {
			out = append(out, e)
		}
	}
	return append(out, "LD_PRELOAD="+initShim)
}

// applyIdentity appends the identity to a copy of the product build.prop,
// which init loads last so its values override the other partitions', and
// binds the copy over the original for this boot only.
func applyIdentity(vals map[string]string) error {
	base, err := os.ReadFile(productProp)
	if err != nil {
		return err
	}
	release := readProp("/system/build.prop", "ro.build.version.release")
	buildID := readProp("/system/build.prop", "ro.build.id")
	if release == "" || buildID == "" {
		return errors.New("no ro.build.version.release or ro.build.id in /system/build.prop")
	}
	props := identityProps(vals, release, buildID)
	if err := os.MkdirAll(identityDir, 0o755); err != nil {
		return err
	}
	out := filepath.Join(identityDir, "build.prop")
	content := strings.TrimRight(string(base), "\n") + "\n\n# popcan identity\n" + strings.Join(props, "\n") + "\n"
	if err := os.WriteFile(out, []byte(content), 0o644); err != nil {
		return err
	}
	_ = syscall.Unmount(productProp, syscall.MNT_DETACH)
	if err := syscall.Mount(out, productProp, "", syscall.MS_BIND, ""); err != nil {
		return fmt.Errorf("bind %s over %s: %w", out, productProp, err)
	}
	return nil
}

func writeCACerts(cas []caFile) error {
	if len(cas) == 0 {
		return nil
	}
	if err := os.MkdirAll(caDir, 0o755); err != nil {
		return err
	}
	for i, c := range cas {
		if err := os.WriteFile(filepath.Join(caDir, fmt.Sprintf("%s.%d", c.name, i)), c.pem, 0o644); err != nil {
			return err
		}
	}
	return nil
}
