//go:build it && linux

package it

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"golang.org/x/sys/unix"
)

const (
	dnsListener = 17053
	dnsRouteA   = 17212
	dnsRouteB   = 17213
	dnsRouteTCP = 17112
	dnsSuffix   = ".popcan-it.example"
	chromePkg   = "org.chromium.chrome"
)

var (
	answerListener = netip.MustParseAddr("198.51.100.53")
	answerA        = netip.MustParseAddr("198.51.100.1")
	answerB        = netip.MustParseAddr("198.51.100.2")
)

type seen struct {
	mu    sync.Mutex
	names map[string][]string
}

func (s *seen) add(who, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.names[who] = append(s.names[who], strings.ToLower(name))
}

func (s *seen) has(who, part string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.names[who] {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

func (s *seen) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprint(s.names)
}

func qname(q []byte) (string, int) {
	var parts []string
	i := 12
	for i < len(q) && q[i] != 0 {
		l := int(q[i])
		if l > 63 || i+1+l > len(q) {
			return "", -1
		}
		parts = append(parts, string(q[i+1:i+1+l]))
		i += l + 1
	}
	if i+5 > len(q) {
		return "", -1
	}
	return strings.Join(parts, "."), i + 5
}

func answer(q []byte, ip netip.Addr) []byte {
	_, end := qname(q)
	if len(q) < 12 || end < 0 {
		return nil
	}
	r := append([]byte{}, q[:end]...)
	r[2], r[3] = 0x81, 0x80
	binary.BigEndian.PutUint16(r[6:], 0)
	binary.BigEndian.PutUint16(r[8:], 0)
	binary.BigEndian.PutUint16(r[10:], 0)
	if binary.BigEndian.Uint16(q[end-4:]) == 1 {
		binary.BigEndian.PutUint16(r[6:], 1)
		a := ip.As4()
		r = append(r, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 5, 0, 4)
		r = append(r, a[:]...)
	}
	return r
}

func serveDNSTCP(t *testing.T, port int, ip netip.Addr, who string, s *seen) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				orig, err := originalDst(c.(*net.TCPConn))
				if err != nil {
					return
				}
				if orig.Port() != 53 {
					s.add(who+"-tcp", orig.Addr().String())
					return
				}
				var n [2]byte
				if _, err := io.ReadFull(c, n[:]); err != nil {
					return
				}
				q := make([]byte, binary.BigEndian.Uint16(n[:]))
				if _, err := io.ReadFull(c, q); err != nil {
					return
				}
				name, _ := qname(q)
				s.add(who, name)
				a := answer(q, ip)
				binary.BigEndian.PutUint16(n[:], uint16(len(a)))
				_, _ = c.Write(append(n[:], a...))
			}()
		}
	}()
}

func serveDNSUDP(t *testing.T, port int, ip netip.Addr, who string, s *seen) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, src, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			name, _ := qname(buf[:n])
			s.add(who, name)
			_, _ = pc.WriteTo(answer(buf[:n], ip), src)
		}
	}()
}

func serveDNSTProxy(t *testing.T, port int, ip netip.Addr, who string, s *seen) {
	t.Helper()
	lc := net.ListenConfig{Control: transparent}
	pc, err := lc.ListenPacket(context.Background(), "udp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("tproxy listener: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	uc := pc.(*net.UDPConn)
	go func() {
		buf, oob := make([]byte, 2048), make([]byte, 512)
		for {
			n, oobn, _, src, err := uc.ReadMsgUDPAddrPort(buf, oob)
			if err != nil {
				return
			}
			var orig netip.AddrPort
			msgs, _ := unix.ParseSocketControlMessage(oob[:oobn])
			for _, m := range msgs {
				if m.Header.Level == unix.SOL_IP && m.Header.Type == unix.IP_ORIGDSTADDR && len(m.Data) >= 8 {
					orig = netip.AddrPortFrom(netip.AddrFrom4([4]byte(m.Data[4:8])), binary.BigEndian.Uint16(m.Data[2:4]))
				}
			}
			if orig.Port() != 53 {
				continue
			}
			name, _ := qname(buf[:n])
			s.add(who, name)
			d := net.Dialer{LocalAddr: net.UDPAddrFromAddrPort(orig), Control: transparent}
			if rc, err := d.Dial("udp4", netip.AddrPortFrom(src.Addr().Unmap(), src.Port()).String()); err == nil {
				_, _ = rc.Write(answer(buf[:n], ip))
				_ = rc.Close()
			}
		}
	}()
}

type uplink struct {
	mu   sync.Mutex
	dns  [][]byte
	dot  int
	dots map[uint16]bool
	far  map[byte]int
	on   map[int]int
	stop func()
}

func sniff(t *testing.T) *uplink {
	t.Helper()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, int(htons(unix.ETH_P_ALL)))
	if err != nil {
		t.Fatalf("packet socket: %v", err)
	}
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		t.Fatal(err)
	}
	u := &uplink{dots: map[uint16]bool{}, far: map[byte]int{}, on: map[int]int{}}
	done := make(chan struct{})
	u.stop = func() { close(done); _ = unix.Close(fd) }
	t.Cleanup(func() {
		u.stop()
		if !t.Failed() {
			return
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		for index, n := range u.on {
			if i, err := net.InterfaceByIndex(index); err == nil {
				t.Logf("%d packets to or from the far host on %s", n, i.Name)
			}
		}
	})
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 200000})
	go func() {
		buf := make([]byte, 65536)
		for {
			select {
			case <-done:
				return
			default:
			}
			n, from, err := unix.Recvfrom(fd, buf, 0)
			if err != nil {
				continue
			}
			ll, ok := from.(*unix.SockaddrLinklayer)
			if !ok || ll.Ifindex == lo.Index || n < 14 || binary.BigEndian.Uint16(buf[12:14]) != unix.ETH_P_IP {
				continue
			}
			ip := buf[14:n]
			if len(ip) < 20 {
				continue
			}
			hl := int(ip[0]&0x0f) * 4
			if far := net.ParseIP(farPeer).To4(); far.Equal(ip[12:16]) || far.Equal(ip[16:20]) {
				u.mu.Lock()
				u.on[ll.Ifindex]++
				u.mu.Unlock()
			}
			if len(ip) >= hl+8 && netip.AddrFrom4([4]byte(ip[16:20])).String() == farPeer && !(ip[9] == unix.IPPROTO_TCP && len(ip) < hl+20) &&
				!(ip[9] == unix.IPPROTO_TCP && int(binary.BigEndian.Uint16(ip[2:])) <= hl+int(ip[hl+12]>>4)*4) {
				u.mu.Lock()
				u.far[ip[9]]++
				u.mu.Unlock()
			}
			if len(ip) < hl+20 || (ip[9] != unix.IPPROTO_UDP && ip[9] != unix.IPPROTO_TCP) {
				continue
			}
			dport := binary.BigEndian.Uint16(ip[hl+2:])
			u.mu.Lock()
			switch dport {
			case 53:
				u.dns = append(u.dns, append([]byte{}, ip[hl:]...))
			case 853:
				from := binary.BigEndian.Uint16(ip[hl:])
				again := ip[9] == unix.IPPROTO_TCP && ip[hl+13]&2 != 0 && u.dots[from]
				u.dots[from] = true
				if !again {
					u.dot++
				}
			}
			u.mu.Unlock()
		}
	}()
	return u
}

func htons(v uint16) uint16 { return v<<8 | v>>8 }

func (u *uplink) saw(part string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	var b []byte
	for _, l := range strings.Split(part, ".") {
		b = append(b, byte(len(l)))
		b = append(b, l...)
	}
	for _, p := range u.dns {
		if bytes.Contains(bytes.ToLower(p), b) {
			return true
		}
	}
	return false
}

func (u *uplink) dotPackets() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.dot
}

func fresh(tag string) string {
	return tag + strconv.FormatInt(time.Now().UnixNano()+launches.Add(1), 36) + dnsSuffix
}

func lookup(t *testing.T, name string) string {
	t.Helper()
	target := "dns:" + name
	return probeNet(t, []string{target})[target]
}

func TestNetDNS(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 6*time.Minute)
	resetNet(t)
	s := &seen{names: map[string][]string{}}
	serveDNSUDP(t, dnsListener, answerListener, "listener", s)
	serveDNSTCP(t, dnsListener, answerListener, "listener", s)
	serveDNSTProxy(t, dnsRouteA, answerA, "a", s)
	serveDNSTProxy(t, dnsRouteB, answerB, "b", s)
	serveDNSTCP(t, dnsRouteTCP, answerA, "a", s)
	serveDNSTCP(t, dnsRouteTCP+1, answerB, "b", s)
	up := sniff(t)

	direct, dot := fresh("direct-"), up.dotPackets()
	probe(t, 0, url.Values{"net": {"dns:" + direct}})
	eventually(t, 20*time.Second, "a lookup with nothing steered leaves the device", func() bool {
		return up.saw(direct) || up.dotPackets() > dot
	})

	st, err := dev.NetDnsSet(ctx, proto.NetDNSSet{Port: proto.Some(dnsListener)})
	if err != nil {
		t.Fatalf("net.dns.set: %v", err)
	}
	if st.DNS == nil || st.DNS.All {
		t.Fatalf("net.dns.set without all: %+v", st.DNS)
	}
	if st, err = dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, Route: proto.Some("direct")}}}); err != nil {
		t.Fatalf("net.apps.set direct: %v", err)
	}
	if app := netApp(st); app == nil || !app.DNS {
		t.Fatalf("a direct app isn't steered by default: %+v", app)
	}
	steered := fresh("listener-")
	if got := lookup(t, steered); got != "ok:"+answerListener.String() {
		t.Errorf("app lookup with the dns listener: %q", got)
	}
	if up.saw(steered) || !s.has("listener", steered) {
		t.Errorf("app lookup: on the uplink %t, at the listener %t", up.saw(steered), s.has("listener", steered))
	}

	if _, err := dev.NetRoutesSet(ctx, proto.NetRoutesSet{Routes: []proto.Route{{ID: "a", TCP: dnsRouteTCP, UDP: dnsRouteA}, {ID: "b", TCP: dnsRouteTCP + 1, UDP: dnsRouteB}}}); err != nil {
		t.Fatalf("net.routes.set: %v", err)
	}
	st, err = dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, Route: proto.Some("a")}, {Package: chromePkg, Route: proto.Some("b")}}})
	if err != nil || !st.Helper.Applied {
		t.Fatalf("net.apps.set: %+v: %v", st.Helper, err)
	}
	dot = up.dotPackets()
	routed := fresh("route-a-")
	if got := lookup(t, routed); got != "ok:"+answerA.String() {
		t.Errorf("routed app lookup: %q, want route a's answer", got)
	}
	page := fresh("route-b-")
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: "http://" + page + "/"}); err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	deadline := time.Now().Add(40 * time.Second)
	for !(s.has("b", page) && s.has("b-tcp", answerB.String())) && time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
	}
	if !s.has("b", page) || !s.has("b-tcp", answerB.String()) {
		t.Errorf("Chromium on route b: lookup at b %t, connection to b's answer %t, all seen %v", s.has("b", page), s.has("b-tcp", answerB.String()), s.all())
	}
	for _, n := range []string{routed, page} {
		if up.saw(n) {
			t.Errorf("%s leaked to the uplink", n)
		}
		if s.has("listener", n) {
			t.Errorf("%s reached the dns listener instead of its route", n)
		}
	}
	if s.has("b", routed) || s.has("a", page) {
		t.Error("a lookup went through the other app's route")
	}
	if n := up.dotPackets() - dot; n != 0 {
		t.Errorf("%d DNS-over-TLS packets on the uplink while apps are routed", n)
	}

	st, err = dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, Route: proto.Some("direct"), DNS: proto.Some(false)}}})
	if err != nil {
		t.Fatalf("net.apps.set dns false: %v", err)
	}
	if app := netApp(st); app == nil || app.DNS {
		t.Fatalf("dns:false still steered: %+v", app)
	}
	exempt := fresh("exempt-")
	probe(t, 0, url.Values{"net": {"dns:" + exempt}})
	eventually(t, 20*time.Second, "an exempt app's lookup leaves the app", func() bool {
		return up.saw(exempt) || s.has("listener", exempt)
	})
	if !up.saw(exempt) || s.has("listener", exempt) {
		t.Errorf("exempt app lookup: on the uplink %t, at the listener %t", up.saw(exempt), s.has("listener", exempt))
	}
}
