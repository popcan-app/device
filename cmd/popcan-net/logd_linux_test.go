//go:build linux

package main

import (
	"bytes"
	"log"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAndroidLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logdw")
	logger := log.New(androidLog(path), "popcan-net: ", 0)
	logger.Print("nobody listens yet")
	ln, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: path, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	b := make([]byte, 8192)
	for _, tt := range []struct{ in, want string }{
		{"available: led=true", "available: led=true"},
		{strings.Repeat("x", 9000), strings.Repeat("x", maxLogLine)},
	} {
		logger.Print(tt.in)
		_ = ln.SetReadDeadline(time.Now().Add(5 * time.Second))
		n, err := ln.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		if n < 11 || b[0] != 0 || !bytes.Equal(b[11:n], []byte("\x04popcan-net\x00"+tt.want+"\x00")) {
			t.Errorf("an entry of %d bytes: %q", n, b[:min(n, 64)])
		}
	}
}
