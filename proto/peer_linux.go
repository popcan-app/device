package proto

import (
	"net"

	"golang.org/x/sys/unix"
)

func PeerUID(c net.Conn) (uint32, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return 0, ErrPeer
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, ErrPeer
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return 0, ErrPeer
	}
	return cred.Uid, nil
}
