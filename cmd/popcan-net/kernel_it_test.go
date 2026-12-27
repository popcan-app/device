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
	if there, _ := tablesPresent(); there.routed {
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

// read and connect go on after a signal, such as the Go runtime's own preemption, which ends a call that has a timeout.
func read(fd int, b []byte) (n int, err error) {
	for n, err = unix.Read(fd, b); errors.Is(err, unix.EINTR); n, err = unix.Read(fd, b) {
	}
	return n, err
}

func connect(fd int, to unix.Sockaddr) (err error) {
	for err = unix.Connect(fd, to); errors.Is(err, unix.EINTR); err = unix.Connect(fd, to) {
	}
	return err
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
	_, err = read(fd, make([]byte, 16))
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
	if there, _ := tablesPresent(); there.dns {
		t.Fatal("dns tables left after an empty apply")
	}
}

const nobodyFar = "198.51.100.3"

func sockAddr(ip string, port int) (int, unix.Sockaddr) {
	a := net.ParseIP(ip)
	if a4 := a.To4(); a4 != nil {
		return unix.AF_INET, &unix.SockaddrInet4{Port: port, Addr: [4]byte(a4)}
	}
	return unix.AF_INET6, &unix.SockaddrInet6{Port: port, Addr: [16]byte(a)}
}

func resolverSocket(t *testing.T, uid, fam, typ, port int) int {
	t.Helper()
	fd, err := unix.Socket(fam, typ, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	for _, o := range []int{unix.SO_RCVTIMEO, unix.SO_SNDTIMEO} {
		_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, o, &unix.Timeval{Usec: 700000})
	}
	any := map[int]string{unix.AF_INET: "0.0.0.0", unix.AF_INET6: "::"}[fam]
	_, local := sockAddr(any, port)
	if err := unix.Bind(fd, local); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fchown(fd, uid, -1); err != nil {
		t.Fatal(err)
	}
	return fd
}

func ask(fd int, to unix.Sockaddr) string {
	if err := connect(fd, to); err != nil {
		return err.Error()
	}
	if _, err := unix.Write(fd, []byte("network")); err != nil {
		return err.Error()
	}
	b := make([]byte, 64)
	n, err := read(fd, b)
	if err != nil {
		return err.Error()
	}
	return string(b[:n])
}

// A SYN that meets the listener's end of the port's last connection just as it
// closes is lost, and Linux repeats it after a second.
const synRepeated = 5

func askFrom(t *testing.T, uid, port, typ int, ip string) string {
	t.Helper()
	return askWithin(t, uid, port, typ, ip, &unix.Timeval{Sec: synRepeated})
}

func askBriefly(t *testing.T, uid, port, typ int, ip string) string {
	t.Helper()
	return askWithin(t, uid, port, typ, ip, &unix.Timeval{Usec: 700000})
}

func askWithin(t *testing.T, uid, port, typ int, ip string, wait *unix.Timeval) string {
	t.Helper()
	fam, to := sockAddr(ip, 53)
	fd := resolverSocket(t, uid, fam, typ, port)
	defer unix.Close(fd)
	if typ == unix.SOCK_STREAM {
		for _, o := range []int{unix.SO_RCVTIMEO, unix.SO_SNDTIMEO} {
			_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, o, wait)
		}
	}
	if typ == unix.SOCK_STREAM {
		_ = unix.SetsockoptLinger(fd, unix.SOL_SOCKET, unix.SO_LINGER, &unix.Linger{Onoff: 1})
	}
	return ask(fd, to)
}

func answering(t *testing.T, name string, port int) {
	t.Helper()
	for _, ip := range []string{"127.0.0.1", "[::1]"} {
		addr := ip + ":" + strconv.Itoa(port)
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			t.Fatal(err)
		}
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close(); l.Close() })
		go func() {
			b := make([]byte, 64)
			for {
				_, from, err := pc.ReadFrom(b)
				if err != nil {
					return
				}
				_, _ = pc.WriteTo([]byte(name), from)
			}
		}()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_, _ = c.Read(make([]byte, 64))
				_, _ = c.Write([]byte(name))
				_ = c.Close()
			}
		}()
	}
}

func answeringTProxy(t *testing.T, name string, port int) {
	t.Helper()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		fam, local := sockAddr(ip, port)
		level, transparent, recv, orig := unix.SOL_IP, unix.IP_TRANSPARENT, unix.IP_RECVORIGDSTADDR, unix.IP_ORIGDSTADDR
		if fam == unix.AF_INET6 {
			level, transparent, recv, orig = unix.SOL_IPV6, unix.IPV6_TRANSPARENT, unix.IPV6_RECVORIGDSTADDR, unix.IPV6_ORIGDSTADDR
		}
		open := func(at unix.Sockaddr) int {
			fd, err := unix.Socket(fam, unix.SOCK_DGRAM, 0)
			if err != nil {
				t.Error(err)
				return -1
			}
			_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
			for _, o := range []int{transparent, recv} {
				if err := unix.SetsockoptInt(fd, level, o, 1); err != nil {
					t.Error(err)
				}
			}
			if err := unix.Bind(fd, at); err != nil {
				t.Error(err)
			}
			return fd
		}
		fd := open(local)
		t.Cleanup(func() { unix.Close(fd) })
		go func() {
			b, oob := make([]byte, 64), make([]byte, 256)
			for {
				_, oobn, _, from, err := unix.Recvmsg(fd, b, oob, 0)
				if err != nil {
					return
				}
				msgs, _ := unix.ParseSocketControlMessage(oob[:oobn])
				for _, m := range msgs {
					if int(m.Header.Level) != level || int(m.Header.Type) != orig {
						continue
					}
					var at unix.Sockaddr = &unix.SockaddrInet4{Port: int(binary.BigEndian.Uint16(m.Data[2:])), Addr: [4]byte(m.Data[4:])}
					if fam == unix.AF_INET6 {
						at = &unix.SockaddrInet6{Port: int(binary.BigEndian.Uint16(m.Data[2:])), Addr: [16]byte(m.Data[8:])}
					}
					back := open(at)
					_ = unix.Sendto(back, []byte(name), 0, from)
					unix.Close(back)
				}
			}
		}()
	}
}

func sharedPorts(t *testing.T) (*daemon, func(state string)) {
	t.Helper()
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	farNet(t, copyExecutable(t))
	d := &daemon{k: linuxKernel{}, caps: probe(), path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Logf("available %+v", d.caps)
	if !d.caps.DNS || !d.caps.TProxy || !d.caps.IPv6 {
		t.Fatal("not everything is available")
	}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	for i := 0; askFrom(t, 0, 19999, unix.SOCK_DGRAM, farAddr6) != "network"; i++ {
		if i == 5 {
			t.Fatal("no answer over IPv6")
		}
	}
	answering(t, "dns", 7053)
	answering(t, "de", 7303)
	answering(t, "fr", 7305)
	answering(t, "pl", 7102)
	answeringTProxy(t, "pl", 7222)
	return d, func(state string) {
		t.Helper()
		r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303},{"id":"fr","tcp":7105,"dns":7305}],"dns":{"port":7053},"uids":{` + state + `}}}`))
		if !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
}

const sharedUIDs = `"10123":{"route":"pl"},"10124":{"route":"de"},"10125":{"route":"fr"},"10130":{"dns":true},"10026":{}`

var sharedOwners = []struct {
	uid  int
	want string
}{{1000, "network"}, {10026, "network"}, {10130, "dns"}, {10123, "pl"}, {10124, "de"}, {10125, "fr"}}

func refused(got string) bool {
	return got == unix.ECONNREFUSED.Error() || got == unix.EPERM.Error()
}

func TestKernelSharedPort(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	port := 20000
	for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_STREAM} {
		for _, ip := range []string{farAddr, farAddr6} {
			for _, a := range sharedOwners {
				for _, b := range sharedOwners {
					port++
					for i, o := range []struct {
						uid  int
						want string
					}{a, b, a} {
						if got := askFrom(t, o.uid, port, typ, ip); got != o.want {
							t.Errorf("type %d %s, uids %d and %d on one port, lookup %d: answered by %q, want %q", typ, ip, a.uid, b.uid, i+1, got, o.want)
						}
					}
				}
			}
		}
	}
}

func TestKernelSharedPortWithoutZones(t *testing.T) {
	d, apply := sharedPorts(t)
	d.caps.Zones = false
	apply(sharedUIDs)
	port := 22000
	for _, ip := range []string{farAddr, farAddr6} {
		for _, o := range sharedOwners[2:] {
			port++
			if got := askFrom(t, 1000, port, unix.SOCK_DGRAM, ip); got != "network" {
				t.Fatalf("a system lookup: %q", got)
			}
			if got := askFrom(t, o.uid, port, unix.SOCK_DGRAM, ip); got != o.want && !refused(got) {
				t.Errorf("%s: uid %d after the system: %q", ip, o.uid, got)
			}
			if got := askFrom(t, o.uid, port+100, unix.SOCK_DGRAM, ip); got != o.want {
				t.Errorf("%s: uid %d on a port of its own: %q", ip, o.uid, got)
			}
		}
	}
}

func TestKernelSharedPortKnocked(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	port := 23000
	for _, ip := range []string{farAddr, farAddr6} {
		for _, o := range sharedOwners[2:] {
			port++
			fam, to := sockAddr(ip, 7000)
			fd := resolverSocket(t, 0, fam, unix.SOCK_DGRAM, port+100)
			if err := unix.Connect(fd, to); err != nil {
				t.Fatal(err)
			}
			_, _ = unix.Write(fd, fmt.Appendf(nil, "knock %d", port))
			if n, err := read(fd, make([]byte, 64)); err != nil || n == 0 {
				t.Fatalf("the far end did not answer: %v", err)
			}
			unix.Close(fd)
			if got := askFrom(t, o.uid, port, unix.SOCK_DGRAM, ip); got != o.want {
				t.Errorf("%s: uid %d after a packet from the resolver: %q", ip, o.uid, got)
			}
		}
	}
}

func TestKernelSharedPortUnanswered(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	port := 24000
	for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_STREAM} {
		for _, o := range sharedOwners[2:] {
			port++
			_ = askBriefly(t, 1000, port, typ, nobodyFar)
			if got := askFrom(t, o.uid, port, typ, nobodyFar); got != o.want && !(typ == unix.SOCK_STREAM && refused(got)) {
				t.Errorf("type %d: uid %d after a lookup nobody answered: %q", typ, o.uid, got)
			}
		}
	}
}

func TestKernelRouteChangesOnOneSocket(t *testing.T) {
	_, apply := sharedPorts(t)
	for i, ip := range []string{farAddr, farAddr6} {
		fam, to := sockAddr(ip, 53)
		fd := resolverSocket(t, 10124, fam, unix.SOCK_DGRAM, 25000+i)
		defer unix.Close(fd)
		for _, step := range []struct{ state, want string }{
			{`"10124":{}`, "network"}, {`"10124":{"route":"de"}`, "de"}, {`"10124":{"route":"fr"}`, "fr"}, {`"10124":{"dns":true}`, "dns"},
			{`"10124":{"route":"pl"}`, "pl"}, {`"10124":{"route":"de"}`, "de"}, {`"10124":{}`, "network"}, {`"10124":{"route":"pl"}`, "pl"},
		} {
			apply(step.state + `,"10026":{}`)
			if err := unix.Sendto(fd, []byte("network"), 0, to); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 64)
			n, _, err := unix.Recvfrom(fd, b, 0)
			if got := string(b[:max(n, 0)]); err != nil || got != step.want {
				t.Errorf("%s with %s: %q %v, want %q", ip, step.state, got, err, step.want)
			}
		}
	}
}

func TestKernelSharedPortNoListener(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	r := strings.NewReplacer("7053", "7063", "7303", "7313", "7305", "7315", "7222", "7232", "7102", "7112")
	port := 26000
	for _, ip := range []string{farAddr, farAddr6} {
		for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_STREAM} {
			for _, o := range sharedOwners[2:] {
				port++
				apply(sharedUIDs)
				if got := askFrom(t, o.uid, port, typ, ip); got != o.want {
					t.Errorf("%s type %d uid %d: %q", ip, typ, o.uid, got)
				}
				s, err := decodeState([]byte(r.Replace(`{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303},{"id":"fr","tcp":7105,"dns":7305}],"dns":{"port":7053},"uids":{` + sharedUIDs + `}}`)))
				if err != nil {
					t.Fatal(err)
				}
				if err := (linuxKernel{}).apply(compile(s, probe())); err != nil {
					t.Fatal(err)
				}
				if got := askFrom(t, o.uid, port, typ, ip); !refused(got) && !(o.want == "pl" && got == unix.EAGAIN.Error()) {
					t.Errorf("%s type %d uid %d with nobody listening: %q", ip, typ, o.uid, got)
				}
				if got := askFrom(t, 1000, port, typ, ip); got != "network" {
					t.Errorf("%s type %d system lookup after it: %q", ip, typ, got)
				}
			}
		}
	}
}

func TestKernelSharedPortOneListener(t *testing.T) {
	d, _ := sharedPorts(t)
	apply := func(params string) {
		t.Helper()
		if r := d.handle([]byte(`{"method":"apply","params":` + params + `}`)); !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	from := map[string]chan int{}
	for _, ip := range []string{"127.0.0.1", "::1"} {
		pc, err := net.ListenPacket("udp", net.JoinHostPort(ip, "7309"))
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		ports := make(chan int, 16)
		from[ip] = ports
		go func() {
			b := make([]byte, 64)
			for {
				_, a, err := pc.ReadFrom(b)
				if err != nil {
					return
				}
				ports <- a.(*net.UDPAddr).Port
				_, _ = pc.WriteTo([]byte("one"), a)
			}
		}()
	}
	const routes = `"routes":[{"id":"nl","tcp":7103,"dns":7309},{"id":"be","tcp":7105,"dns":7309}],"dns":{"port":7309,"resolver":true}`
	port := 27000
	for _, c := range []struct {
		state  string
		owners map[int]string
	}{
		{`{` + routes + `,"uids":{"10124":{"route":"nl"},"10125":{"route":"be"},"10130":{"dns":true},"1010124":{"route":"be"},"10026":{}}}`,
			map[int]string{10124: "one", 10125: "one", 10130: "one", 1010124: "one", 1051: "one", 10026: "network"}},
		{`{` + routes + `,"default":{"route":"nl"},"uids":{"10125":{"route":"be"},"10026":{}}}`,
			map[int]string{10124: "one", 10125: "one", 1010124: "", 99001: "", 10026: "network", 1000: "network"}},
	} {
		apply(c.state)
		for ip, far := range map[string]string{"127.0.0.1": farAddr, "::1": farAddr6} {
			for a := range c.owners {
				for b := range c.owners {
					port++
					for _, uid := range []int{a, b, a} {
						want := c.owners[uid]
						got := askFrom(t, uid, port, unix.SOCK_DGRAM, far)
						if got != want && !(want == "" && refused(got)) {
							t.Errorf("%s: uids %d and %d, lookup of %d: %q, want %q", far, a, b, uid, got, want)
						}
						if got == "one" {
							if seen := <-from[ip]; seen != port {
								t.Errorf("%s: uids %d and %d: the listener saw port %d, not %d", far, a, b, seen, port)
							}
						}
					}
				}
			}
		}
	}
}

func TestKernelSharedPortWhileRulesChange(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for reloads := range 12 {
			s, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303},{"id":"fr","tcp":7105,"dns":7305}],"dns":{"port":7053},"uids":{"` + strconv.Itoa(10140+reloads%2) + `":{"route":"de"},` + sharedUIDs + `}}`))
			if err == nil {
				err = linuxKernel{}.apply(compile(s, probe()))
			}
			if err != nil {
				t.Errorf("reload %d: %v", reloads, err)
				return
			}
		}
	}()
	for i := 0; ; i++ {
		select {
		case <-done:
			t.Logf("%d lookups", i)
			return
		default:
		}
		o := sharedOwners[(i*5+i/6)%len(sharedOwners)]
		ip := []string{farAddr, farAddr6}[i%2]
		if got := askFrom(t, o.uid, 29000+i%3, unix.SOCK_DGRAM, ip); got != o.want {
			t.Errorf("lookup %d of uid %d to %s: %q, want %q", i, o.uid, ip, got, o.want)
		}
	}
}

func TestKernelConnectsWhileRulesChange(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	answering(t, "fr", 7105)
	apply(sharedUIDs)
	const changes = 150
	done := make(chan struct{})
	go func() {
		defer close(done)
		caps := probe()
		for n := range changes {
			s, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303},{"id":"fr","tcp":7105,"dns":7305}],"dns":{"port":7053},"uids":{"` + strconv.Itoa(10140+n%2) + `":{"route":"de"},` + sharedUIDs + `}}`))
			if err == nil {
				err = linuxKernel{}.apply(compile(s, caps))
			}
			if err != nil {
				t.Errorf("change %d: %v", n, err)
				return
			}
		}
	}()
	turned := 0
	for i := 0; ; i++ {
		select {
		case <-done:
			t.Logf("%d of %d connections refused during %d changes", turned, i, changes)
			if turned > changes/20 {
				t.Errorf("a change of the rules refuses apps whose route stays")
			}
			return
		default:
		}
		uid, ip := 10124+i%2, []string{farAddr, farAddr6}[i/2%2]
		if err := connectAs(t, uid, 38000+i%20000, ip, unix.Timeval{Sec: synRepeated}); err != nil {
			turned++
			if !refused(err.Error()) {
				t.Errorf("connection %d of uid %d to %s: %v", i, uid, ip, err)
			}
		}
	}
}

func TestKernelProbeMeetsNobody(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10 {
			probe()
		}
	}()
	for i := 0; ; i++ {
		select {
		case <-done:
			t.Logf("%d lookups", i)
			return
		default:
		}
		o := sharedOwners[i%len(sharedOwners)]
		kind := i / len(sharedOwners) % 4
		typ, ip := []int{unix.SOCK_DGRAM, unix.SOCK_STREAM}[kind/2], []string{farAddr, farAddr6}[kind%2]
		if got := askFrom(t, o.uid, 38000+i%20000, typ, ip); got != o.want {
			t.Errorf("lookup %d of uid %d, type %d, to %s: %q, want %q", i, o.uid, typ, ip, got, o.want)
		}
	}
}

func TestKernelMostRoutes(t *testing.T) {
	sharedPorts(t)
	s := State{DNS: &DNS{Port: 7053, Resolver: true}, Mitm: &Mitm{TCP: 8181, Ports: []int{80, 443}}, UIDs: map[uint32]Choice{10130: {Route: direct, DNS: true}}}
	for i := range maxRoutes {
		id := "r" + strconv.Itoa(i)
		s.Routes = append(s.Routes, Route{ID: id, TCP: 7400 + i, DNS: 7430 + i})
		for n := range 200 {
			s.UIDs[uint32(11000+200*i+n)] = Choice{Route: id, Mitm: n%2 == 0}
		}
	}
	answering(t, "last", 7430+maxRoutes-1)
	rs := compile(s, probe())
	if err := (linuxKernel{}).apply(rs); err != nil {
		t.Fatal(err)
	}
	progs, closeProgs, err := loadProgs(rs.Progs)
	if err != nil {
		t.Fatal(err)
	}
	defer closeProgs()
	if err := changeInPlace(rs, progs); err != nil {
		t.Fatalf("the same rules once more, in place: %v", err)
	}
	for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_STREAM} {
		if got := askFrom(t, 11000+200*maxRoutes-1, 37000, typ, farAddr); got != "last" {
			t.Errorf("type %d: %q", typ, got)
		}
	}
}
