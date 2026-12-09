//go:build it && linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
	default:
		closedClient(mode, addr)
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

func expectNone(t *testing.T, ch chan string, what string) {
	t.Helper()
	select {
	case got := <-ch:
		t.Fatalf("%s reached the listener (%s)", what, got)
	case <-time.After(500 * time.Millisecond):
	}
}

const dnsState = `{
  "routes": [{"id": "pl", "tcp": 7102, "udp": 7212}],
  "mitm": {"tcp": 8181},
  "dns": {"port": %d, "resolver": true},
  "uids": {
    "10123": {"route": "pl"},
    "10130": {"route": "direct", "dns": true},
    "20130": {"route": "direct", "dns": true},
    "10131": {"route": "direct", "mitm": true, "dns": true}
  }
}`

func fakeTagMap(t *testing.T, dir string) int {
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], unix.BPF_MAP_TYPE_HASH)
	binary.NativeEndian.PutUint32(attr[4:], 8)
	binary.NativeEndian.PutUint32(attr[8:], 8)
	binary.NativeEndian.PutUint32(attr[12:], 16)
	fd, err := bpfCall(unix.BPF_MAP_CREATE, attr)
	if err != nil {
		t.Fatalf("tag map: %v", err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	cookieTagMap = filepath.Join(dir, "cookie_tag_map")
	if err := bpfObjPin(fd, cookieTagMap); err != nil {
		t.Fatal(err)
	}
	return fd
}

func tagAs(t *testing.T, tags int, sock int, uid uint32) {
	cookie, err := unix.GetsockoptUint64(sock, unix.SOL_SOCKET, unix.SO_COOKIE)
	if err != nil {
		t.Fatal(err)
	}
	val := [2]uint32{uid, 0xffffff82}
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], uint32(tags))
	binary.NativeEndian.PutUint64(attr[8:], ptr(&cookie))
	binary.NativeEndian.PutUint64(attr[16:], ptr(&val))
	if _, err := bpfCall(unix.BPF_MAP_UPDATE_ELEM, attr); err != nil {
		t.Fatal(err)
	}
}

func rootQuery(t *testing.T, tags int, uid uint32) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if uid != 0 {
		tagAs(t, tags, fd, uid)
	}
	if err := unix.Sendto(fd, []byte("hi"), 0, &unix.SockaddrInet4{Port: 53, Addr: [4]byte{192, 0, 2, 53}}); err != nil {
		t.Fatal(err)
	}
}

func ownedQuery(t *testing.T, uid int) error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := unix.Fchown(fd, uid, -1); err != nil {
		t.Fatal(err)
	}
	if err := unix.Connect(fd, &unix.SockaddrInet4{Port: 53, Addr: [4]byte{192, 0, 2, 53}}); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.Write(fd, []byte("hi")); err != nil {
		return err
	}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 500000})
	_, err = unix.Read(fd, make([]byte, 16))
	return err
}

func TestKernelDNS(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	caps := probe()
	if !caps.Redirect {
		t.Fatal("redirect unavailable")
	}
	tags := fakeTagMap(t, dir)
	if err := probeDNS(); err != nil {
		t.Fatalf("dns steering unavailable with a tag map: %v", err)
	}
	caps = probe()
	k := linuxKernel{}
	apply := func(port int) {
		s, err := decodeState(fmt.Appendf(nil, dnsState, port))
		if err != nil {
			t.Fatal(err)
		}
		rs := compile(s, caps)
		if err := k.apply(rs); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if fixed, err := k.repair(rs); err != nil || fixed {
			t.Fatalf("repair of intact rules: %t %v", fixed, err)
		}
	}
	apply(7053)
	t.Cleanup(func() { _ = k.apply(Ruleset{}) })
	if out, err := exec.Command("nft", "list", "table", "ip", dnsTable).CombinedOutput(); err == nil {
		t.Logf("%s", out)
	}

	bin := copyExecutable(t)
	dnsUDP, dnsTCP, tcpPL, mitm := udpOne(t, 7053), acceptOne(t, 7053), acceptOne(t, 7102), acceptOne(t, 8181)

	for _, uid := range []uint32{10130, 20130, 10131} {
		runAs(t, bin, uid, "udp", "192.0.2.53:53")
		expect(t, dnsUDP, "")
		if out := runAs(t, bin, uid, "tcp", "192.0.2.53:53"); out != "ok" {
			t.Fatalf("uid %d dns over tcp: %s", uid, out)
		}
		expect(t, dnsTCP, "192.0.2.53:53")
		for _, mode := range []string{"tcp", "udp"} {
			if out := runAs(t, bin, uid, mode, "192.0.2.53:853"); out == "ok" {
				t.Fatalf("uid %d reached %s 853", uid, mode)
			}
		}
	}
	rootQuery(t, tags, 10130)
	expect(t, dnsUDP, "")
	rootQuery(t, tags, 0)
	expectNone(t, dnsUDP, "an untagged root query")
	rootQuery(t, tags, 1000)
	expectNone(t, dnsUDP, "a root query tagged for uid 1000")
	rootQuery(t, tags, 10132)
	expectNone(t, dnsUDP, "a root query tagged for an uncovered app")
	rootQuery(t, tags, aidDNS)
	expect(t, dnsUDP, "")
	if out := runAs(t, bin, 10130, "tcp", "127.0.0.1:7102"); out != "ok" {
		t.Fatalf("loopback from a dns uid: %s", out)
	}
	expect(t, tcpPL, "127.0.0.1:7102")
	if out := runAs(t, bin, 10130, "tcp", "192.0.2.14:80"); out == "ok" {
		t.Fatal("tcp of a dns-only uid was redirected")
	}
	if out := runAs(t, bin, 10131, "tcp", "192.0.2.12:443"); out != "ok" {
		t.Fatalf("uid 10131 mitm: %s", out)
	}
	expect(t, mitm, "192.0.2.12:443")
	for _, uid := range []uint32{0, 1000, 10132} {
		runAs(t, bin, uid, "udp", "192.0.2.53:53")
		expectNone(t, dnsUDP, fmt.Sprintf("dns of uid %d", uid))
	}
	ownedQuery(t, 10130)
	expect(t, dnsUDP, "")
	ownedQuery(t, 10132)
	expectNone(t, dnsUDP, "a lookup owned by an uncovered app")
	if caps.TProxy {
		udpPL := tproxyOne(t, 7212)
		runAs(t, bin, 10123, "udp", "192.0.2.53:53")
		expect(t, udpPL, "192.0.2.53:53")
		expectNone(t, dnsUDP, "dns of a routed uid")
		ownedQuery(t, 10123)
		expect(t, udpPL, "192.0.2.53:53")
		expectNone(t, dnsUDP, "a resolver lookup of a routed uid")
		rootQuery(t, tags, aidDNS)
		expect(t, dnsUDP, "")

		s, _ := decodeState(fmt.Appendf(nil, strings.Replace(dnsState, `, "resolver": true`, "", 1), 7053))
		if err := k.apply(compile(s, caps)); err != nil {
			t.Fatal(err)
		}
		if err := ownedQuery(t, aidDNS); !errors.Is(err, unix.ECONNREFUSED) && !errors.Is(err, unix.EPERM) {
			t.Fatalf("an unattributed resolver lookup while an app is routed: %v", err)
		}
		if err := ownedQuery(t, 1000); errors.Is(err, unix.ECONNREFUSED) || errors.Is(err, unix.EPERM) {
			t.Fatal("a system lookup was rejected")
		}
		rootQuery(t, tags, aidDNS)
		expectNone(t, dnsUDP, "a resolver lookup without all")
		ownedQuery(t, 10123)
		expect(t, udpPL, "192.0.2.53:53")
	}

	apply(7054)
	if out := runAs(t, bin, 10130, "tcp", "192.0.2.53:53"); out == "ok" {
		t.Fatal("dns over tcp got through with the listener down")
	}
	if out := runAs(t, bin, 10130, "udp", "192.0.2.53:53"); out == "ok" {
		t.Fatal("dns over udp got an answer with the listener down")
	}
	expectNone(t, dnsUDP, "dns for a missing listener")

	if err := exec.Command("nft", "delete", "table", "ip6", dnsTable).Run(); err != nil {
		t.Fatal(err)
	}
	s, _ := decodeState(fmt.Appendf(nil, dnsState, 7054))
	if fixed, err := k.repair(compile(s, caps)); err != nil || !fixed {
		t.Fatalf("repair after a deleted dns table: %t %v", fixed, err)
	}
	if err := k.apply(Ruleset{}); err != nil {
		t.Fatal(err)
	}
	if _, dns, _ := tablesPresent(); dns {
		t.Fatal("dns tables left after an empty apply")
	}
}
