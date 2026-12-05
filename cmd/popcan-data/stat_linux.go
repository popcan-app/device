package main

import "golang.org/x/sys/unix"

func fileLabel(fd int) string {
	buf := make([]byte, 256)
	n, err := unix.Fgetxattr(fd, "security.selinux", buf)
	if err != nil || n <= 0 {
		return ""
	}
	for n > 0 && buf[n-1] == 0 {
		n--
	}
	return string(buf[:n])
}
