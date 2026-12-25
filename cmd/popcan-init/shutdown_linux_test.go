//go:build linux

package main

import (
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

func TestHostSyscalls(t *testing.T) {
	s := hostSyscalls[runtime.GOARCH]
	if s.arch != auditArch() || s.swapoff != unix.SYS_SWAPOFF || s.ioctl[0] != unix.SYS_IOCTL {
		t.Fatalf("the numbers of %s are not the kernel's: %+v", runtime.GOARCH, s)
	}
}
