//go:build linux

package main

import (
	"runtime"

	"golang.org/x/sys/unix"
)

func allowDumpableRestore() error {
	arch := uint32(unix.AUDIT_ARCH_AARCH64)
	if runtime.GOARCH == "amd64" {
		arch = unix.AUDIT_ARCH_X86_64
	}
	return installFilter(dumpableFilter(arch, unix.SYS_PRCTL))
}
