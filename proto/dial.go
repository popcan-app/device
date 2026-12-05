package proto

import (
	"context"
	"errors"
	"net"
)

const (
	SocketDevice     = "popcan.device"
	SocketPackages   = "popcan.packages"
	SocketScreen     = "popcan.screen"
	SocketFiles      = "popcan.files"
	SocketLogs       = "popcan.logs"
	SocketAppData    = "popcan.appdata"
	SocketCameraFeed = "popcan.camera.feed"
	SocketMicrophone = "popcan.microphone"
	SocketAudio      = "popcan.audio"
)

var Sockets = []string{SocketDevice, SocketPackages, SocketScreen, SocketFiles, SocketLogs, SocketAppData, SocketCameraFeed, SocketMicrophone, SocketAudio}

var ErrNoRoute = errors.New("proto: no address for that socket")

type Dialer interface {
	Dial(ctx context.Context, socket string) (net.Conn, error)
}

type DialerFunc func(ctx context.Context, socket string) (net.Conn, error)

func (f DialerFunc) Dial(ctx context.Context, socket string) (net.Conn, error) { return f(ctx, socket) }

type AbstractDialer struct{}

func (AbstractDialer) Dial(ctx context.Context, socket string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", "@"+socket)
}

type TCPDialer map[string]string

func (t TCPDialer) Dial(ctx context.Context, socket string) (net.Conn, error) {
	addr, ok := t[socket]
	if !ok {
		return nil, ErrNoRoute
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}
