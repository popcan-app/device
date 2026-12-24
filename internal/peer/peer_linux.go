package peer

import (
	"net"

	"golang.org/x/sys/unix"
)

func Cred(c *net.UnixConn) (*unix.Ucred, bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, false
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return nil, false
	}
	return cred, true
}

func Admit(c *net.UnixConn, packages string) (uid uint32, ok bool) {
	cred, ok := Cred(c)
	if !ok {
		return ^uint32(0), false
	}
	list, _ := ReadList(packages)
	return cred.Uid, Allowed(cred.Uid, list)
}
