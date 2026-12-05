package proto

import (
	"context"
	"errors"
	"net"
)

var ErrPeer = errors.New("proto: the socket is served by another uid")

type PeerDialer struct {
	Dialer Dialer
	UID    uint32
}

func (p PeerDialer) Dial(ctx context.Context, socket string) (net.Conn, error) {
	c, err := p.Dialer.Dial(ctx, socket)
	if err != nil {
		return nil, err
	}
	uid, err := PeerUID(c)
	if err != nil || uid != p.UID {
		c.Close()
		return nil, ErrPeer
	}
	return c, nil
}
