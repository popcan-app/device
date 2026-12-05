package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

func serve(t *testing.T, srv *prototest.Server, socket string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.Serve(socket, c)
		}
	}()
	return ln.Addr().String()
}

func TestAgainstPrototest(t *testing.T) {
	st := prototest.Default()
	st.Logs = []proto.LogEntry{{Time: 1, Level: "W", Tag: "app", Message: "hi"}}
	st.APKs = map[string][]prototest.APK{"app.example": {{Name: "base.apk", Data: []byte("base")}, {Name: "split_config.ru.apk", Split: "config.ru", Data: []byte("ru")}}}
	srv := prototest.New(st)
	t.Cleanup(srv.Close)
	device := serve(t, srv, proto.SocketDevice)
	files := serve(t, srv, proto.SocketFiles)
	packages := serve(t, srv, proto.SocketPackages)
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "b.txt")
	steps := [][]string{
		{"hello"},
		{"call", "display.list"},
		{"screenshot", "-format", "png", filepath.Join(dir, "s.png")},
		{"web", "pages"},
		{"-files", "push", src, "/Download/a.txt"},
		{"-files", "pull", "/Download/a.txt", dst},
		{"-packages", "export", "app.example", filepath.Join(dir, "export")},
	}
	for _, s := range steps {
		addr := device
		switch s[0] {
		case "-files":
			addr, s = files, s[1:]
		case "-packages":
			addr, s = packages, s[1:]
		}
		if err := run(addr, 5*time.Second, s); err != nil {
			t.Fatalf("%v: %v", s, err)
		}
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "hello" {
		t.Fatalf("pulled %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "export", "split_config.ru.apk")); err != nil || string(b) != "ru" {
		t.Fatalf("exported split %q %v", b, err)
	}
	if err := run(packages, time.Second, []string{"export", "app.missing", filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("exported a missing package")
	}
	if err := run(files, time.Second, []string{"pull", "/Android/data/x", dst}); err == nil {
		t.Fatal("app-private path pulled")
	}
}
