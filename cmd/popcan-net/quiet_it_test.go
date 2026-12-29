//go:build it && linux

package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestKernelClosedBeforeTheRouteEarly(t *testing.T) {
	d, apply := sharedPorts(t)
	d.caps.DNS = false
	apply(`"10124":{"route":"de"}`)
	nft(t, "add table inet hold; add chain inet hold post { type filter hook postrouting priority 300; }; add rule inet hold post tcp sport 52000-52010 tcp flags & (fin | psh) != 0 drop")
	t.Cleanup(func() { _ = exec.Command("nft", "delete table inet hold").Run() })
	for i, ip := range []string{farAddr, farAddr6} {
		fam, to := sockAddr(ip, 7000)
		fd := socketOf(t, 10123, fam, unix.SOCK_STREAM, 52000+i)
		if err := connect(fd, to); err != nil {
			t.Fatal(err)
		}
		if _, err := unix.Write(fd, make([]byte, 500)); err != nil {
			t.Fatal(err)
		}
		unix.Close(fd)
	}
	apply(sharedUIDs)
	u := watchUplink(t, 52000, 52010)
	nft(t, "delete table inet hold")
	time.Sleep(1500 * time.Millisecond)
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets of connections closed before their app got a route:%s", n, what)
	}
}

func TestKernelPingsWhileRulesAreReplaced(t *testing.T) {
	d, _ := sharedPorts(t)
	caps := d.caps
	caps.DNS = false
	apply := func(id string) {
		t.Helper()
		s, err := decodeState(fmt.Appendf(nil, `{"routes":[{"id":%q,"tcp":7102,"udp":7222}],"uids":{"10124":{"route":%q}}}`, id, id))
		if err == nil {
			err = linuxKernel{}.apply(compile(s, caps))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	apply("aa")
	left := sniff(t)
	var stop atomic.Bool
	wg := flood(t, 10124, unix.SOCK_DGRAM, unix.IPPROTO_ICMP, farAddr, 0, []byte{8, 0, 0, 0, 0, 0, 0, 1, 'h', 'i'}, &stop)
	wg2 := flood(t, 10124, unix.SOCK_DGRAM, 0, farAddr, 7000, []byte("hi"), &stop)
	for n := range 200 {
		id := []string{"bb", "aa"}[n%2]
		nft(t, "add chain inet popcan_route r_"+id+"_tcp { type filter hook output priority 5; }")
		apply(id)
	}
	stop.Store(true)
	wg.Wait()
	wg2.Wait()
	got := left()
	t.Logf("%d left", len(got))
	if len(got) > 0 {
		t.Errorf("%v", got[0])
	}
}

func join(t *testing.T, fd int, group string) {
	t.Helper()
	ifi, err := net.InterfaceByName("far0")
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP(group)
	if v := ip.To4(); v != nil {
		err = unix.SetsockoptIPMreqn(fd, unix.IPPROTO_IP, unix.IP_ADD_MEMBERSHIP, &unix.IPMreqn{Multiaddr: [4]byte(v), Ifindex: int32(ifi.Index)})
	} else {
		err = unix.SetsockoptIPv6Mreq(fd, unix.IPPROTO_IPV6, unix.IPV6_JOIN_GROUP, &unix.IPv6Mreq{Multiaddr: [16]byte(ip.To16()), Interface: uint32(ifi.Index)})
	}
	if err != nil {
		t.Fatalf("join %s: %v", group, err)
	}
}

func TestKernelGroupsOfRoutedApps(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	u := watchUplink(t, 0, 0)
	joined := func(uid int, groups ...string) {
		for _, g := range groups {
			fam, _ := sockAddr(g, 0)
			fd := socketOf(t, uid, fam, unix.SOCK_DGRAM, 0)
			join(t, fd, g)
			time.Sleep(50 * time.Millisecond)
			t.Cleanup(func() { unix.Close(fd) })
		}
	}
	joined(10123, "239.77.1.2", "232.77.1.2", "ff15::77:1:2", "ff02::77:1:2")
	fd := socketOf(t, 10123, unix.AF_INET6, unix.SOCK_DGRAM, 0)
	join(t, fd, "ff15::77:1:3")
	unix.Close(fd)
	joined(1000, "224.0.0.251", "ff02::fb")
	if out, err := exec.Command("ip", "-6", "addr", "add", "fd99::abcd/64", "dev", "far0").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	time.Sleep(12 * time.Second)
	u.mu.Lock()
	defer u.mu.Unlock()
	named := func(ip string) int {
		p := net.ParseIP(ip)
		raw := []byte(p.To16())
		if v := p.To4(); v != nil {
			raw = v
		}
		n := 0
		for _, b := range u.packets {
			if bytes.Contains(b, raw) {
				n++
			}
		}
		return n
	}
	for _, g := range []string{"239.77.1.2", "232.77.1.2", "ff15::77:1:2", "ff02::77:1:2", "ff15::77:1:3"} {
		if n := named(g); n > 0 {
			t.Errorf("%d packets named %s, which an app on a route had joined", n, g)
		}
	}
	for _, g := range []string{"224.0.0.251", "ff02::fb", "ff02::1:ff00:abcd"} {
		if n := named(g); n == 0 {
			t.Errorf("nothing named %s, which the phone needs", g)
		}
	}
	for kind, n := range u.seen {
		t.Logf("%d %s", n, kind)
	}
}

func inNameOf(t *testing.T, ip string, port int, to unix.Sockaddr, data string) {
	t.Helper()
	fam, from := sockAddr(ip, port)
	fd, err := unix.Socket(fam, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	level, transparent := unix.SOL_IP, unix.IP_TRANSPARENT
	if fam == unix.AF_INET6 {
		level, transparent = unix.SOL_IPV6, unix.IPV6_TRANSPARENT
	}
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	if err := unix.SetsockoptInt(fd, level, transparent, 1); err != nil {
		t.Fatal(err)
	}
	if err := unix.Bind(fd, from); err != nil {
		t.Fatal(err)
	}
	t.Logf("answer in the name of %s: %v", ip, unix.Sendto(fd, []byte(data), 0, to))
}

func TestKernelAddressLost(t *testing.T) {
	_, apply := sharedPorts(t)
	if err := os.WriteFile("/proc/sys/net/ipv4/conf/far0/promote_secondaries", []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	for _, at := range []string{"127.0.0.1:7103", "[::1]:7103"} {
		l, err := net.Listen("tcp", at)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				accepted <- c
			}
		}()
	}
	run := func(t *testing.T, args string) {
		t.Helper()
		if out, err := exec.Command("ip", strings.Fields(args)...).CombinedOutput(); err != nil {
			t.Fatalf("ip %s: %v %s", args, err, out)
		}
	}
	run(t, "addr add 198.51.100.77/24 dev far0")
	run(t, "-6 addr add fd99::77/64 dev far0 nodad")
	port := 63000
	for i, a := range []struct{ far, first, again, back string }{
		{farAddr, "198.51.100.1/24", "route replace 198.51.100.1 via " + farAddr, "route del 198.51.100.1"},
		{farAddr6, "fd99::1/64", "-6 route replace fd99::1 via " + farAddr6, "-6 route del fd99::1"},
	} {
		for _, then := range []string{sharedUIDs, ``} {
			t.Run(a.far+" "+then, func(t *testing.T) {
				run(t, "addr replace "+a.first+" dev far0"+[]string{"", " nodad"}[i])
				time.Sleep(50 * time.Millisecond)
				apply(sharedUIDs)
				own, _, _ := net.ParseCIDR(a.first)
				fam, app := sockAddr(own.String(), port)
				_, far := sockAddr(a.far, 7000)
				bound := func(uid, typ int) int {
					fd := socketAs(t, uid, fam, typ, 0)
					t.Cleanup(func() { unix.Close(fd) })
					if err := unix.Bind(fd, app); err != nil {
						t.Fatal(err)
					}
					if err := connect(fd, far); err != nil {
						t.Fatal(err)
					}
					return fd
				}
				udpApp, tcpApp := bound(10123, unix.SOCK_DGRAM), bound(10124, unix.SOCK_STREAM)
				_ = unix.SetsockoptTimeval(udpApp, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1})
				if got, err := talk(udpApp); got != "pl" {
					t.Fatalf("%q %v", got, err)
				}
				c := <-accepted
				defer c.Close()
				u := watchUplink(t, 7000, 7103)
				w := watchUplink(t, port, port)
				run(t, "addr del "+a.first+" dev far0")
				run(t, a.again)
				defer run(t, a.back)
				_, werr := c.Write([]byte("an answer"))
				apply(then)
				_, err := c.Write([]byte("an answer"))
				t.Logf("the listener writes: %v, %v", werr, err)
				inNameOf(t, a.far, 7000, app, "an answer")
				_, _ = unix.Write(udpApp, []byte("network"))
				_, _ = unix.Write(tcpApp, []byte("network"))
				time.Sleep(500 * time.Millisecond)
				if n, what := u.took(); n > 0 {
					t.Errorf("%d answers of a listener left the phone:%s", n, what)
				}
				if n, what := w.took(); n > 0 {
					t.Errorf("%d packets of the app left the phone:%s", n, what)
				}
			})
			port++
		}
	}
}

func TestKernelLastAcknowledgementWithoutADefaultNetwork(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	slowly(t, 7103)
	for _, args := range []string{"rule add fwmark 0x64/0xffff lookup 100 pref 9000", "route add 198.51.100.0/24 dev far0 table 100", "route del 198.51.100.0/24 dev far0",
		"-6 rule add fwmark 0x64/0xffff lookup 100 pref 9000", "-6 route add fd99::/64 dev far0 table 100", "-6 route del fd99::/64 dev far0"} {
		if out, err := exec.Command("ip", strings.Fields(args)...).CombinedOutput(); err != nil {
			t.Fatalf("ip %s: %v %s", args, err, out)
		}
	}
	_ = exec.Command("ip", "route", "del", "default").Run()
	for _, args := range []string{"route get " + farAddr, "-6 route get " + farAddr6} {
		if out, err := exec.Command("ip", strings.Fields(args)...).CombinedOutput(); err == nil {
			t.Fatalf("there still is a default network: %s", out)
		}
	}
	u := watchUplink(t, 51000, 51999)
	for i := range 400 {
		fam, to := sockAddr([]string{farAddr, farAddr6}[i%2], 7000)
		fd := socketOf(t, 10124, fam, unix.SOCK_STREAM, 51000+i)
		if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_MARK, 0x64); err != nil {
			t.Fatal(err)
		}
		if err := connect(fd, to); err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		if got, err := talk(fd); got != "de" {
			t.Fatalf("connection %d: %q %v", i, got, err)
		}
		unix.Close(fd)
	}
	time.Sleep(400 * time.Millisecond)
	if n := unfinished(t, 7103); n > 0 {
		t.Errorf("the listener still waits for the end of %d of 400 connections", n)
	}
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets went past the route:%s", n, what)
	}
}

func slowly(t *testing.T, port int) {
	t.Helper()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(ip, fmt.Sprint(port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					b := make([]byte, 64)
					_, _ = c.Read(b)
					_, _ = c.Write([]byte("de"))
					_, _ = c.Read(b)
					time.Sleep(200 * time.Millisecond)
					_ = c.Close()
				}()
			}
		}()
	}
}
