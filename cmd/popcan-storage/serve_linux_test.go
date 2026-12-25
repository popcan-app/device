//go:build linux

package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyItsPeerIsAnswered(t *testing.T) {
	t.Parallel()
	me := uint32(os.Getuid())
	for _, tt := range []struct {
		name, line, want string
		uid              uint32
	}{
		{"the peer", "18 10065\n", "free\n", me},
		{"another uid", "18 10065\n", "", me + 1},
		{"no request", "all\n", "", me},
		{"a long request", "18 10065                                  \n", "", me},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(t.TempDir(), "s"), Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() { _ = serve(ln, tt.uid) }()
			c, err := net.Dial("unix", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_, _ = io.WriteString(c, tt.line)
			if got, _ := io.ReadAll(c); string(got) != tt.want {
				t.Errorf("got %q", got)
			}
		})
	}
}
