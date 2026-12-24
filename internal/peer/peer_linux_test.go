package peer

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestAdmitReadsTheUidOfTheSocket(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d, err := net.Dial("unix", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	c, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	uid, ok := Admit(c, filepath.Join(dir, "no-list"))
	if uid != uint32(os.Getuid()) || ok != (uid == 0) {
		t.Fatalf("Admit = %d, %t for uid %d without a list", uid, ok, os.Getuid())
	}
	c.Close()
	if uid, ok := Admit(c, filepath.Join(dir, "no-list")); ok || uid == 0 {
		t.Fatalf("a closed socket was admitted as %d", uid)
	}
}
