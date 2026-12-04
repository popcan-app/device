package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fakeFeed(t *testing.T, reply string) (string, chan map[string]any, chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	headers, bodies := make(chan map[string]any, 1), make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		in := bufio.NewReader(c)
		line, _ := in.ReadString('\n')
		var h map[string]any
		_ = json.Unmarshal([]byte(line), &h)
		headers <- h
		_, _ = c.Write([]byte(reply + "\n"))
		b, _ := io.ReadAll(in)
		bodies <- b
	}()
	return ln.Addr().String(), headers, bodies
}

func TestFeedCamera(t *testing.T) {
	addr, headers, bodies := fakeFeed(t, `{"ok":true}`)
	img := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(img, []byte("jpeg!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(addr, time.Second, []string{"camera", "-camera", "front", "-fps", "100", "-duration", "25ms", img}); err != nil {
		t.Fatal(err)
	}
	h := <-headers
	if h["camera"] != "front" || h["format"] != "jpeg" {
		t.Fatalf("header %v", h)
	}
	b := <-bodies
	if len(b) < 9 || binary.BigEndian.Uint32(b) != 5 || string(b[4:9]) != "jpeg!" || len(b)%9 != 0 {
		t.Fatalf("frames %q", b)
	}
}

func TestFeedMicrophone(t *testing.T) {
	addr, headers, bodies := fakeFeed(t, `{"ok":true}`)
	if err := run(addr, time.Second, []string{"microphone", "-tone", "1000", "-duration", "40ms"}); err != nil {
		t.Fatal(err)
	}
	h := <-headers
	if h["format"] != "s16le" || h["rate"] != float64(48000) || h["channels"] != float64(1) {
		t.Fatalf("header %v", h)
	}
	if b := <-bodies; len(b) != 48000*2*40/1000 {
		t.Fatalf("got %d bytes", len(b))
	}
}

func TestFeedRefused(t *testing.T) {
	addr, _, _ := fakeFeed(t, `{"ok":false,"error":"rate: 48000"}`)
	if err := run(addr, time.Second, []string{"microphone", "-duration", "10ms"}); err == nil {
		t.Fatal("want an error")
	}
}
