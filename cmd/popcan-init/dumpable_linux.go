//go:build linux

package main

import (
	"runtime"

	"golang.org/x/sys/unix"
)

func auditArch() uint32 {
	if runtime.GOARCH == "amd64" {
		return unix.AUDIT_ARCH_X86_64
	}
	return unix.AUDIT_ARCH_AARCH64
}

func allowDumpableRestore() error {
	return installFilter(dumpableFilter(auditArch(), unix.SYS_PRCTL))
}
