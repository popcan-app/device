//go:build linux

package main

import (
	"fmt"
	"runtime"

	"golang.org/x/sys/unix"
)

func protectHost(data string) error {
	var fs unix.Statfs_t
	if err := unix.Statfs(data, &fs); err != nil {
		return err
	}
	calls, ok := hostSyscalls[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("no system call numbers for %s", runtime.GOARCH)
	}
	return installFilter(hostFilter(calls, fs.Type == unix.F2FS_SUPER_MAGIC))
}

// dropReboot takes CAP_SYS_BOOT from Android. Its init shuts down on the
// runtime's SIGTERM, and ends instead of calling reboot(2), only without it.
func dropReboot() error {
	hdr := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var caps [2]unix.CapUserData
	if err := unix.Capget(&hdr, &caps[0]); err != nil {
		return err
	}
	caps[0].Inheritable &^= 1 << unix.CAP_SYS_BOOT
	if err := unix.Capset(&hdr, &caps[0]); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_CAPBSET_DROP, unix.CAP_SYS_BOOT, 0, 0, 0)
}
