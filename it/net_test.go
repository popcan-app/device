//go:build it && linux

package it

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"golang.org/x/sys/unix"
)

const (
	routeTCP   = 17102
	routeUDP   = 17202
	mitmTCP    = 17181
	sidecarAPI = 17300
	farHost    = "203.0.113.10"
)

type accepted struct {
	orig  netip.AddrPort
	owner proto.NetOwner
	err   error
}

func transparent(_, _ string, c syscall.RawConn) error {
	var serr error
	err := c.Control(func(fd uintptr) {
		serr = unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_TRANSPARENT, 1)
		if serr == nil {
			serr = unix.SetsockoptInt(int(fd), unix.SOL_IP, unix.IP_RECVORIGDSTADDR, 1)
		}
		if serr == nil {
			serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
		}
	})
	if err != nil {
		return err
	}
	return serr
}

func originalDst(c *net.TCPConn) (netip.AddrPort, error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return netip.AddrPort{}, err
	}
	var mreq *unix.IPv6Mreq
	var serr error
	if err := raw.Control(func(fd uintptr) { mreq, serr = unix.GetsockoptIPv6Mreq(int(fd), unix.SOL_IP, unix.SO_ORIGINAL_DST) }); err != nil {
		return netip.AddrPort{}, err
	}
	if serr != nil {
		return netip.AddrPort{}, serr
	}
	b := mreq.Multiaddr
	return netip.AddrPortFrom(netip.AddrFrom4([4]byte{b[4], b[5], b[6], b[7]}), binary.BigEndian.Uint16(b[2:4])), nil
}

func owner(ctx context.Context, proto_ string, src, dst netip.AddrPort) (proto.NetOwner, error) {
	return dev.NetOwner(ctx, proto.NetOwnerRequest{Proto: proto_, Src: src.Addr().String(), SrcPort: int(src.Port()), Dst: dst.Addr().String(), DstPort: int(dst.Port())})
}

func listenTCP(t *testing.T, port int, tag string) <-chan accepted {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	out := make(chan accepted, 16)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			tc := c.(*net.TCPConn)
			orig, err := originalDst(tc)
			a := accepted{orig: orig, err: err}
			if err == nil {
				src := tc.RemoteAddr().(*net.TCPAddr).AddrPort()
				a.owner, a.err = owner(context.Background(), "tcp", netip.AddrPortFrom(src.Addr().Unmap(), src.Port()), orig)
			}
			_, _ = fmt.Fprintf(c, "%s_%s\n", tag, orig)
			_ = c.Close()
			out <- a
		}
	}()
	return out
}

func listenUDP(t *testing.T, port int) <-chan accepted {
	t.Helper()
	lc := net.ListenConfig{Control: transparent}
	pc, err := lc.ListenPacket(context.Background(), "udp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("tproxy listener: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	uc := pc.(*net.UDPConn)
	out := make(chan accepted, 16)
	go func() {
		buf, oob := make([]byte, 2048), make([]byte, 512)
		for {
			_, oobn, _, src, err := uc.ReadMsgUDPAddrPort(buf, oob)
			if err != nil {
				return
			}
			a := accepted{}
			msgs, err := unix.ParseSocketControlMessage(oob[:oobn])
			if err != nil {
				out <- accepted{err: err}
				continue
			}
			for _, m := range msgs {
				if m.Header.Level == unix.SOL_IP && m.Header.Type == unix.IP_ORIGDSTADDR && len(m.Data) >= 8 {
					a.orig = netip.AddrPortFrom(netip.AddrFrom4([4]byte(m.Data[4:8])), binary.BigEndian.Uint16(m.Data[2:4]))
				}
			}
			if !a.orig.IsValid() {
				out <- accepted{err: fmt.Errorf("no IP_ORIGDSTADDR")}
				continue
			}
			src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
			a.owner, a.err = owner(context.Background(), "udp", src, a.orig)
			d := net.Dialer{LocalAddr: net.UDPAddrFromAddrPort(a.orig), Control: transparent}
			if rc, err := d.Dial("udp4", src.String()); err == nil {
				_, _ = fmt.Fprintf(rc, "udp_%s", a.orig)
				_ = rc.Close()
			} else if a.err == nil {
				a.err = err
			}
			out <- a
		}
	}()
	return out
}

func next(t *testing.T, ch <-chan accepted, what string) accepted {
	t.Helper()
	select {
	case a := <-ch:
		if a.err != nil {
			t.Fatalf("%s: %v", what, a.err)
		}
		return a
	case <-time.After(20 * time.Second):
		t.Fatalf("%s: nothing reached the listener", what)
	}
	return accepted{}
}

func resetNet(t *testing.T) {
	t.Cleanup(func() { _, _ = dev.NetReset(ctxFor(t, 30*time.Second)) })
}

func TestNetRoute(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	resetNet(t)
	tcp := listenTCP(t, routeTCP, "route")
	udp := listenUDP(t, routeUDP)
	st, err := dev.NetRoutesSet(ctx, proto.NetRoutesSet{Routes: []proto.Route{{ID: "it", TCP: routeTCP, UDP: routeUDP}}})
	if err != nil {
		t.Fatalf("net.routes.set: %v", err)
	}
	if !st.Available.Redirect || !st.Available.TProxy || !st.Available.Led || !st.Available.Timeout || len(st.Degraded) > 0 {
		t.Fatalf("kernel support %+v degraded %v", st.Available, st.Degraded)
	}
	st, err = dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, Route: proto.Some("it")}}})
	if err != nil || !st.Helper.Applied {
		t.Fatalf("net.apps.set: %+v: %v", st.Helper, err)
	}
	tcpTarget, udpTarget := "tcp:"+farHost+":80", "udp:"+farHost+":5353"
	r := probeNet(t, []string{tcpTarget, udpTarget})
	if want := "ok:route_" + farHost + ":80"; r[tcpTarget] != want {
		t.Errorf("probe tcp: %q, want %q", r[tcpTarget], want)
	}
	if want := "ok:udp_" + farHost + ":5353"; r[udpTarget] != want {
		t.Errorf("probe udp: %q, want %q", r[udpTarget], want)
	}
	for _, c := range []struct {
		ch   <-chan accepted
		what string
		port uint16
	}{{tcp, "tcp route", 80}, {udp, "udp tproxy", 5353}} {
		a := next(t, c.ch, c.what)
		if a.orig.Addr().String() != farHost || a.orig.Port() != c.port {
			t.Errorf("%s: original destination %s", c.what, a.orig)
		}
		if a.owner.UID != probeUID || a.owner.Route != "it" || a.owner.Mitm {
			t.Errorf("%s: net.owner uid %d route %q mitm %v", c.what, a.owner.UID, a.owner.Route, a.owner.Mitm)
		}
	}
	if _, err := dev.NetAppsClear(ctx); err != nil {
		t.Fatal(err)
	}
	if r := probeNet(t, []string{"tcp:127.0.0.1:" + strconv.Itoa(routeTCP)}); r["tcp:127.0.0.1:"+strconv.Itoa(routeTCP)] != "refused" {
		t.Errorf("direct app reached the route listener port: %v", r)
	}
}

func TestNetMitm(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	resetNet(t)
	mitm := listenTCP(t, mitmTCP, "mitm")
	_, err := dev.NetRoutesSet(ctx, proto.NetRoutesSet{Routes: []proto.Route{}, Mitm: proto.Some(proto.Mitm{TCP: mitmTCP, Ports: []int{443}})})
	if err != nil {
		t.Fatalf("net.routes.set mitm: %v", err)
	}
	if _, err := dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, Route: proto.Some("direct"), Mitm: proto.Some(true), Decrypt: proto.Some("window")}}}); err != nil {
		t.Fatalf("net.apps.set: %v", err)
	}
	target := "tcp:" + farHost + ":443"
	if r := probeNet(t, []string{target}); r[target] != "ok:mitm_"+farHost+":443" {
		t.Fatalf("probe: %q", r[target])
	}
	a := next(t, mitm, "mitm")
	if a.owner.UID != probeUID || !a.owner.Mitm || a.owner.Decrypt != "window" || a.owner.Decrypting {
		t.Fatalf("owner without a window: %+v", a.owner)
	}
	changed := dev.Subscribe(16, proto.EventNetChanged)
	defer changed.Close()
	st, err := dev.NetMitmWindow(ctx, proto.MitmWindowOpen{Packages: []string{probePkg}, DurationMs: 4000})
	if err != nil {
		t.Fatalf("net.mitm.window: %v", err)
	}
	if app := netApp(st); app == nil || !app.Decrypting || app.WindowUntil == 0 || len(st.Windows) != 1 {
		t.Fatalf("state with a window: %+v", app)
	}
	if r := probeNet(t, []string{target}); r[target] != "ok:mitm_"+farHost+":443" {
		t.Fatalf("probe in window: %q", r[target])
	}
	if a := next(t, mitm, "mitm in window"); !a.owner.Decrypting || a.owner.WindowUntil == 0 {
		t.Fatalf("owner in window: %+v", a.owner)
	}
	deadline := time.After(20 * time.Second)
	for {
		st, err = dev.NetState(ctx)
		if err == nil && len(st.Windows) == 0 {
			break
		}
		select {
		case <-changed.C:
		case <-time.After(time.Second):
		case <-deadline:
			t.Fatal("window never expired")
		}
	}
	if app := netApp(st); app == nil || app.Decrypting || !app.Mitm {
		t.Fatalf("state after expiry: %+v", app)
	}
	until := time.Now().Add(3 * time.Second).UnixMilli()
	if _, err := dev.NetAppsSet(ctx, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: probePkg, MitmUntil: proto.Some(until)}}}); err != nil {
		t.Fatalf("mitmUntil: %v", err)
	}
	deadline = time.After(20 * time.Second)
	for {
		st, err = dev.NetState(ctx)
		if app := netApp(st); err == nil && app != nil && !app.Mitm {
			break
		}
		select {
		case <-time.After(time.Second):
		case <-deadline:
			t.Fatal("mitmUntil never dropped the choice")
		}
	}
}

func netApp(st proto.NetState) *proto.NetApp {
	for i := range st.Apps {
		if st.Apps[i].Package == probePkg {
			return &st.Apps[i]
		}
	}
	return nil
}

func TestIsolation(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 4*time.Minute)
	resetNet(t)
	peer := envPeer(t)
	l, err := net.Listen("tcp", "[::]:"+strconv.Itoa(sidecarAPI))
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
			_, _ = c.Write([]byte("sidecar\n"))
			_ = c.Close()
		}
	}()
	serveWeb(t)
	if _, err := dev.NetRoutesSet(ctx, proto.NetRoutesSet{Routes: []proto.Route{{ID: "it", TCP: routeTCP, UDP: routeUDP}}}); err != nil {
		t.Fatal(err)
	}
	iso, err := dev.NetIsolationSet(ctx, proto.IsolationSet{Ports: []int{sidecarAPI}, Subnets: []string{"192.0.2.0/24"}})
	if err != nil || !iso.Applied || len(iso.ExtraSubnets) != 1 || iso.ExtraSubnets[0] != "192.0.2.0/24" {
		t.Fatalf("net.isolation.set: %+v: %v", iso, err)
	}
	t.Cleanup(func() { _, _ = dev.NetIsolationSet(ctxFor(t, 30*time.Second), proto.IsolationSet{Ports: []int{}}) })
	for _, p := range []int{5555, routeTCP, routeUDP, sidecarAPI} {
		if !contains(iso.Ports, p) {
			t.Fatalf("port %d not guarded: %v", p, iso.Ports)
		}
	}
	tcpTargets := []string{"127.0.0.1:5555", "[::1]:5555", "127.0.0.2:5555", "127.0.0.1:" + strconv.Itoa(sidecarAPI), "[::1]:" + strconv.Itoa(sidecarAPI), peer}
	for _, a := range localAddrs(t) {
		tcpTargets = append(tcpTargets, a+":5555", a+":"+strconv.Itoa(sidecarAPI))
	}
	sockets := []string{"popcan.device", "popcan.net", "popcan.data", "popcan.web", "popcan.packages", "popcan.screen", "popcan.files", "popcan.logs", "popcan.appdata"}
	var targets []string
	for _, x := range tcpTargets {
		targets = append(targets, "tcp:"+x)
	}
	for _, s := range sockets {
		targets = append(targets, "unix:"+s)
	}
	control, extra := "tcp:127.0.0.1:"+webPort, "tcp:192.0.2.1:80"
	targets = append(targets, control, extra)
	r := probeNet(t, targets)
	if !strings.HasPrefix(r[control], "ok:") {
		t.Fatalf("the probe can't reach an unguarded loopback port: %q", r[control])
	}
	if r[extra] != "refused" {
		t.Errorf("app uid to an extra subnet: %q, want refused", r[extra])
	}
	for _, x := range tcpTargets {
		if got := r["tcp:"+x]; got != "refused" {
			t.Errorf("app uid to %s: %q, want refused", x, got)
		}
		if err := rootDial(x); err != nil {
			t.Errorf("root to %s: %v", x, err)
		}
	}
	for _, s := range sockets {
		if got := r["unix:"+s]; got != "closed" {
			t.Errorf("app uid to @%s: %q, want closed", s, got)
		}
		if err := rootUnix(s); err != nil {
			t.Errorf("root to @%s: %v", s, err)
		}
	}
}

func contains(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func envPeer(t *testing.T) string {
	t.Helper()
	p := strings.TrimSpace(os.Getenv("IT_PEER"))
	if p == "" {
		t.Fatal("IT_PEER unset")
	}
	return p
}

func rootDial(addr string) error {
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
}

func rootUnix(name string) error {
	c, err := net.DialTimeout("unix", "@"+name, 3*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	b := make([]byte, 1)
	_, err = c.Read(b)
	if ne, ok := err.(net.Error); ok && ne.Timeout() {
		return nil
	}
	if err != nil {
		return fmt.Errorf("closed: %w", err)
	}
	return nil
}
