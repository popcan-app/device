//go:build it && linux

package main

import (
	"net"
	"os/exec"
	"strings"
	"testing"
)

func listen(t *testing.T, addr string) {
	ln, err := net.Listen("tcp", addr)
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
			c.Close()
		}
	}()
}

func TestGuardKernel(t *testing.T) {
	for _, args := range [][]string{{"link", "add", "eth9", "type", "dummy"}, {"addr", "add", "10.99.0.1/24", "dev", "eth9"}, {"link", "set", "eth9", "up"}} {
		if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			t.Fatalf("ip %v: %v %s", args, err, out)
		}
	}
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "eth9").Run() })
	c := Container{Interfaces: []Iface{{Name: "eth9", Prefixes: []string{"10.99.0.1/24"}}}}
	g, err := buildGuard(c, GuardConfig{Ports: []int{9000}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyGuardTable(g); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = exec.Command("nft", "delete", "table", "inet", guardTableName).Run() })
	if present, err := (linuxGuard{}).guardPresent(); err != nil || !present {
		t.Fatalf("present %t %v", present, err)
	}
	if out, err := exec.Command("nft", "list", "table", "inet", guardTableName).CombinedOutput(); err == nil {
		t.Logf("%s", out)
	}
	listen(t, "0.0.0.0:5555")
	listen(t, "127.0.0.1:9000")
	listen(t, "127.0.0.1:7777")
	listen(t, "10.99.0.1:8080")

	bin := copyExecutable(t)
	refused := func(out string) bool { return strings.Contains(out, "refused") }
	for _, uid := range []uint32{10123, 20123, 99001, 1010123, 1099001, 12310123, 100012345} {
		for _, addr := range []string{"127.0.0.1:5555", "127.0.0.2:5555", "10.99.0.1:5555", "127.0.0.1:9000", "10.99.0.1:8080", "10.99.0.2:80"} {
			if out := runAs(t, bin, uid, "tcp", addr); !refused(out) {
				t.Errorf("app uid %d reached %s: %s", uid, addr, out)
			}
		}
		if out := runAs(t, bin, uid, "tcp", "127.0.0.1:7777"); out != "ok" {
			t.Errorf("app uid %d lost an unprotected loopback port: %s", uid, out)
		}
	}
	for _, uid := range []uint32{0, 1000, 2000, 65532, 101000} {
		for _, addr := range []string{"127.0.0.1:5555", "10.99.0.1:5555", "127.0.0.1:9000", "10.99.0.1:8080"} {
			if out := runAs(t, bin, uid, "tcp", addr); out != "ok" {
				t.Errorf("uid %d could not reach %s: %s", uid, addr, out)
			}
		}
	}
}
