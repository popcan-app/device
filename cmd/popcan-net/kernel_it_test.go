//go:build it && linux

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestHelperClient(t *testing.T) {
	mode := os.Getenv("POPCAN_NET_CLIENT")
	if mode == "" {
		t.Skip("helper")
	}
	addr := os.Getenv("POPCAN_NET_ADDR")
	switch mode {
	case "tcp":
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			fmt.Print("error ", err)
			os.Exit(0)
		}
		_, _ = c.Write([]byte("hi"))
		_ = c.Close()
		fmt.Print("ok")
	case "udp":
		c, err := net.Dial("udp", addr)
		if err != nil {
			fmt.Print("error ", err)
			os.Exit(0)
		}
		_, _ = c.Write([]byte("hi"))
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		b := make([]byte, 16)
		_, err = c.Read(b)
		if err != nil {
			fmt.Print("error ", err)
			os.Exit(0)
		}
		fmt.Print("ok")
	}
	os.Exit(0)
}

func runAs(t *testing.T, bin string, uid uint32, mode, addr string) string {
	t.Helper()
	cmd := exec.Command(bin, "-test.run=^TestHelperClient$")
	cmd.Env = append(os.Environ(), "POPCAN_NET_CLIENT="+mode, "POPCAN_NET_ADDR="+addr)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: uid}}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("client uid %d: %v", uid, err)
	}
	return string(out)
}

func copyExecutable(t *testing.T) string {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "popcan-net-it")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst := filepath.Join(dir, "it")
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(f, src); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return dst
}

func origDst(t *testing.T, c net.Conn) string {
	raw, err := c.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var addr string
	_ = raw.Control(func(fd uintptr) {
		m, err := unix.GetsockoptIPv6Mreq(int(fd), unix.SOL_IP, 80)
		if err != nil {
			t.Error(err)
			return
		}
		b := m.Multiaddr
		addr = net.JoinHostPort(net.IP(b[4:8]).String(), strconv.Itoa(int(binary.BigEndian.Uint16(b[2:4]))))
	})
	return addr
}

func acceptOne(t *testing.T, port int) chan string {
	ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			got <- origDst(t, c)
			c.Close()
		}
	}()
	return got
}

func tproxyOne(t *testing.T, port int) chan string {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []int{unix.IP_TRANSPARENT, unix.IP_RECVORIGDSTADDR} {
		if err := unix.SetsockoptInt(fd, unix.SOL_IP, o, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	got := make(chan string, 4)
	go func() {
		b, oob := make([]byte, 64), make([]byte, 256)
		for {
			_, oobn, _, _, err := unix.Recvmsg(fd, b, oob, 0)
			if err != nil {
				return
			}
			msgs, _ := unix.ParseSocketControlMessage(oob[:oobn])
			for _, m := range msgs {
				if m.Header.Level == unix.SOL_IP && m.Header.Type == unix.IP_ORIGDSTADDR && len(m.Data) >= 8 {
					got <- net.JoinHostPort(net.IP(m.Data[4:8]).String(), strconv.Itoa(int(binary.BigEndian.Uint16(m.Data[2:4]))))
				}
			}
		}
	}()
	return got
}

func udpOne(t *testing.T, port int) chan string {
	c, err := net.ListenPacket("udp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	got := make(chan string, 4)
	go func() {
		b := make([]byte, 64)
		for {
			_, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			got <- from.String()
		}
	}()
	return got
}

func expect(t *testing.T, ch chan string, want string) {
	t.Helper()
	select {
	case got := <-ch:
		if want != "" && got != want {
			t.Fatalf("listener saw %s, want %s", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("listener got nothing, want %s", want)
	}
}

func TestKernel(t *testing.T) {
	caps := probe()
	t.Logf("caps %+v", caps)
	if !caps.Redirect {
		t.Fatal("redirect unavailable")
	}
	s, err := decodeState([]byte(fullState))
	if err != nil {
		t.Fatal(err)
	}
	rs := compile(s, caps)
	k := linuxKernel{}
	if err := k.apply(rs); err != nil {
		t.Fatalf("apply: %v", err)
	}
	t.Cleanup(func() { _ = k.apply(Ruleset{}) })
	if out, err := exec.Command("nft", "list", "table", "inet", tableName).CombinedOutput(); err == nil {
		t.Logf("%s", out)
	}
	if fixed, err := k.repair(rs); err != nil || fixed {
		t.Fatalf("repair of intact rules: %t %v", fixed, err)
	}

	bin := copyExecutable(t)
	tcpPL, tcpUS, mitm := acceptOne(t, 7102), acceptOne(t, 7104), acceptOne(t, 8181)

	if out := runAs(t, bin, 10123, "tcp", "192.0.2.10:80"); out != "ok" {
		t.Fatalf("uid 10123 tcp: %s", out)
	}
	expect(t, tcpPL, "192.0.2.10:80")
	if out := runAs(t, bin, 10125, "tcp", "192.0.2.11:5222"); out != "ok" {
		t.Fatalf("uid 10125 tcp: %s", out)
	}
	expect(t, tcpUS, "192.0.2.11:5222")
	if out := runAs(t, bin, 10126, "tcp", "192.0.2.12:443"); out != "ok" {
		t.Fatalf("uid 10126 mitm: %s", out)
	}
	expect(t, mitm, "192.0.2.12:443")
	if out := runAs(t, bin, 10127, "tcp", "192.0.2.13:22"); out != "ok" {
		t.Fatalf("uid 10127 mitm non-https: %s", out)
	}
	expect(t, tcpPL, "192.0.2.13:22")
	if out := runAs(t, bin, 10129, "tcp", "127.0.0.1:7102"); out != "ok" {
		t.Fatalf("loopback from a direct uid: %s", out)
	}
	expect(t, tcpPL, "127.0.0.1:7102")
	if out := runAs(t, bin, 10129, "tcp", "192.0.2.14:80"); out == "ok" {
		t.Fatal("direct uid was redirected")
	}
	if out := runAs(t, bin, 10125, "udp", "192.0.2.15:9999"); out == "ok" {
		t.Fatal("udp of a tcp-only route got through")
	}
	if out := runAs(t, bin, 10126, "udp", "192.0.2.15:443"); out == "ok" {
		t.Fatal("quic of a mitm uid got through")
	}

	dnsDE := udpOne(t, 7303)
	runAs(t, bin, 10124, "udp", "192.0.2.53:53")
	expect(t, dnsDE, "")

	if caps.TProxy {
		udpPL := tproxyOne(t, 7202)
		runAs(t, bin, 10123, "udp", "192.0.2.16:3478")
		expect(t, udpPL, "192.0.2.16:3478")
	}

	if rs.Policy {
		rules, err := ourRules(unix.AF_INET)
		if err != nil || len(rules) != 1 {
			t.Fatalf("rules %v %v", rules, err)
		}
		if err := exec.Command("ip", "rule", "del", "pref", strconv.Itoa(rulePref)).Run(); err != nil {
			t.Fatalf("ip rule del: %v", err)
		} else {
			if fixed, err := k.repair(rs); err != nil || !fixed {
				t.Fatalf("repair after a flushed rule: %t %v", fixed, err)
			}
		}
	}

	if err := k.apply(Ruleset{}); err != nil {
		t.Fatal(err)
	}
	if present, _ := tablePresent(); present {
		t.Fatal("table left after an empty apply")
	}
	if rules, _ := ourRules(unix.AF_INET); len(rules) != 0 {
		t.Fatal("policy rule left after an empty apply")
	}
}
