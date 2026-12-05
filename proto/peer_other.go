//go:build !linux

package proto

import "net"

func PeerUID(net.Conn) (uint32, error) { return 0, ErrPeer }
