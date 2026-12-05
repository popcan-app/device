package proto

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPeerDialer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	d := DialerFunc(func(ctx context.Context, _ string) (net.Conn, error) {
		var nd net.Dialer
		return nd.DialContext(ctx, "unix", path)
	})
	me := uint32(os.Getuid())
	c, err := PeerDialer{Dialer: d, UID: me}.Dial(context.Background(), SocketDevice)
	if runtime.GOOS != "linux" {
		if !errors.Is(err, ErrPeer) {
			t.Fatalf("non-linux: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("own uid refused: %v", err)
	}
	c.Close()
	if _, err := (PeerDialer{Dialer: d, UID: me + 1}).Dial(context.Background(), SocketDevice); !errors.Is(err, ErrPeer) {
		t.Fatalf("other uid: %v", err)
	}
}
