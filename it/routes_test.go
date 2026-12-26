//go:build it && linux

package it

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

const (
	farPeer    = "203.0.113.77"
	farPort    = 7401
	routeTCP2  = 17104
	routeUDP2  = 17204
	routeDNS2  = 17304
	squatDNS   = 17153
	sharedPkgA = fixturePkg + ".shareda"
	sharedPkgB = fixturePkg + ".sharedb"
)

func (u *uplink) toFar(proto byte) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.far[proto]
}

func farRoute(t *testing.T) {
	t.Helper()
	gw := net.ParseIP(os.Getenv("IT_FAR"))
	if gw == nil {
		t.Fatal("IT_FAR unset")
	}
	r := &netlink.Route{Dst: &net.IPNet{IP: net.ParseIP(farPeer).To4(), Mask: net.CIDRMask(32, 32)}, Gw: gw}
	if err := netlink.RouteReplace(r); err != nil {
		t.Fatalf("route to the far host: %v", err)
	}
	t.Cleanup(func() { _ = netlink.RouteDel(r) })
}

func startNet(t *testing.T, target string) func(timeout time.Duration) string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"net": {target}})
	prefix := "PROBE net " + id + " " + target + " "
	return func(timeout time.Duration) string {
		t.Helper()
		return strings.TrimPrefix(probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, timeout), prefix)
	}
}

func eventually(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s: not within %s", what, d)
		}
	}
}

func uninstall(t *testing.T, pkg string) {
	t.Helper()
	if _, err := dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: pkg}); err != nil {
		t.Fatalf("uninstall %s: %v", pkg, err)
	}
}

func installProbe(t *testing.T) {
	t.Helper()
	ctx := ctxFor(t, 2*time.Minute)
	if _, err := install(ctx, filepath.Join(assets, "probe.apk"), "it-probe", true); err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Cleanup(func() {
		if uid, err := uidOf(ctxFor(t, time.Minute), probePkg); err == nil {
			probeUID = uid
		}
	})
}

func setRoutes(t *testing.T, routes ...proto.Route) {
	t.Helper()
	if _, err := dev.NetRoutesSet(ctxFor(t, time.Minute), proto.NetRoutesSet{Routes: routes}); err != nil {
		t.Fatalf("net.routes.set: %v", err)
	}
}

func choose(t *testing.T, c ...proto.NetAppChoice) proto.NetState {
	t.Helper()
	st, err := dev.NetAppsSet(ctxFor(t, time.Minute), proto.NetAppsSet{Apps: c})
	if err != nil || !st.Helper.Applied {
		t.Fatalf("net.apps.set: %+v: %v", st.Helper, err)
	}
	return st
}

func drain(ch <-chan accepted) (n int) {
	for {
		select {
		case <-ch:
			n++
		case <-time.After(200 * time.Millisecond):
			return n
		}
	}
}

func TestRouteNewApp(t *testing.T) {
	phase(t, "")
	resetNet(t)
	farRoute(t)
	up := sniff(t)
	udp := listenUDP(t, routeUDP)
	listenTCP(t, routeTCP, "route")
	spray := "spray:" + farPeer + ":9"
	if startNet(t, spray)(30 * time.Second); up.toFar(unix.IPPROTO_UDP) == 0 {
		t.Fatal("the uplink capture misses a direct app's datagrams")
	}
	setRoutes(t, proto.Route{ID: "it", TCP: routeTCP, UDP: routeUDP})
	for _, c := range []struct {
		name  string
		setup func(t *testing.T)
	}{
		{"default", func(t *testing.T) {
			if _, err := dev.NetDefaultSet(ctxFor(t, time.Minute), proto.NetDefault{Route: "it"}); err != nil {
				t.Fatal(err)
			}
		}},
		{"pending choice", func(t *testing.T) {
			if _, err := dev.NetDefaultSet(ctxFor(t, time.Minute), proto.NetDefault{Route: "direct"}); err != nil {
				t.Fatal(err)
			}
			choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("it")})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.setup(t)
			uninstall(t, probePkg)
			before, done := up.toFar(unix.IPPROTO_UDP), make(chan struct{})
			go func() {
				defer close(done)
				ctx := ctxFor(t, time.Minute)
				for i := range 8 {
					file := []string{"fixture.apk", "fixture-v2.apk"}[i%2]
					_, _ = install(ctx, filepath.Join(assets, "fixtures", file), "it-churn-"+strconv.Itoa(i), false)
					if i%2 == 1 {
						_, _ = dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg})
					}
				}
			}()
			installProbe(t)
			startNet(t, spray)(40 * time.Second)
			<-done
			if n := up.toFar(unix.IPPROTO_UDP) - before; n != 0 {
				t.Errorf("%d datagrams of a just installed app on the uplink", n)
			}
			if drain(udp) == 0 {
				t.Error("nothing of the new app reached its route")
			}
		})
	}
}

func appOf(st proto.NetState, pkg string) proto.NetApp {
	for _, a := range st.Apps {
		if a.Package == pkg {
			return a
		}
	}
	return proto.NetApp{}
}

func TestRoutePending(t *testing.T) {
	phase(t, "")
	resetNet(t)
	ctx := ctxFor(t, 4*time.Minute)
	setRoutes(t, proto.Route{ID: "it", TCP: routeTCP, UDP: routeUDP})
	fixture := func(file string) {
		t.Helper()
		if _, err := install(ctx, filepath.Join(assets, "fixtures", file), "it-"+file, false); err != nil {
			t.Fatal(err)
		}
	}
	fixture("fixture.apk")
	choose(t, proto.NetAppChoice{Package: fixturePkg, Route: proto.Some("direct")})
	uninstall(t, fixturePkg)
	if _, err := dev.NetDefaultSet(ctx, proto.NetDefault{Route: "it"}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.NetDefaultSet(ctx, proto.NetDefault{Route: "direct"}); err != nil {
		t.Fatal(err)
	}
	pending := choose(t, proto.NetAppChoice{Package: fixturePkg, Route: proto.Some("it")})
	if !slices.ContainsFunc(pending.Held, func(h proto.NetHeld) bool { return h.Package == "com.android.providers.downloads" }) {
		t.Errorf("the download service is not held while an app may be on a route: %+v", pending.Held)
	}
	if a := appOf(pending, fixturePkg); a.UID != nil || a.Route != "it" || pending.NewApps != "reject" {
		t.Errorf("choice of an uninstalled package: %+v, newApps %q", a, pending.NewApps)
	}
	fixture("fixture.apk")
	st, err := dev.NetState(ctx)
	if a := appOf(st, fixturePkg); err != nil || a.UID == nil || a.Route != "it" || st.NewApps != "default" {
		t.Errorf("reinstalled with a tightened choice: %+v %v, newApps %q", a, err, st.NewApps)
	}
	uninstall(t, fixturePkg)
	choose(t, proto.NetAppChoice{Package: fixturePkg, Route: proto.Clear[string]()})

	fixture("fixture-shared-a.apk")
	t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: sharedPkgA}) })
	uid, err := uidOf(ctx, sharedPkgA)
	if err != nil {
		t.Fatal(err)
	}
	choose(t, proto.NetAppChoice{UID: &uid, Route: proto.Some("direct")}, proto.NetAppChoice{Package: sharedPkgB, Route: proto.Some("it")})
	changed := dev.Subscribe(256, proto.EventNetChanged)
	fixture("fixture-shared-b.apk")
	t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: sharedPkgB}) })
	early := false
	for drained := false; !drained; {
		select {
		case e := <-changed.C:
			var ns proto.NetState
			if e.Decode(&ns) != nil {
				continue
			}
			for _, a := range ns.Apps {
				if a.UID != nil && *a.UID == uid && a.Route == "it" && len(a.Packages) == 1 {
					early = true
				}
			}
		default:
			drained = true
		}
	}
	changed.Close()
	if !early {
		t.Error("the shared uid took the joining package's choice only after the package was in it")
	}
	st, err = dev.NetState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range st.Apps {
		if a.UID != nil && *a.UID == uid {
			n++
			if a.Route != "it" || len(a.Packages) != 2 {
				t.Errorf("shared uid after a stricter package joined: %+v", a)
			}
		}
	}
	if n == 0 {
		t.Error("the shared uid is not listed")
	}
}

func TestRouteMove(t *testing.T) {
	phase(t, "")
	resetNet(t)
	farRoute(t)
	up := sniff(t)
	tick := func() int { return up.toFar(unix.IPPROTO_TCP) }
	listenTCP(t, routeTCP, "route")
	setRoutes(t, proto.Route{ID: "it", TCP: routeTCP, UDP: routeUDP}, proto.Route{ID: "b", TCP: routeTCP2, UDP: routeUDP2})
	b := listenTCP(t, routeTCP2, "b")
	keep := startNet(t, "keep:"+farPeer+":"+strconv.Itoa(farPort))
	eventually(t, 20*time.Second, "a direct connection on the uplink", func() bool { return tick() > 5 })
	choose(t, proto.NetAppChoice{Package: chromePkg, Route: proto.Some("it")})
	was := tick()
	time.Sleep(time.Second)
	if tick()-was < 3 {
		t.Error("the connection of an app whose choice did not change was cut")
	}
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("it")})
	was = tick()
	time.Sleep(2 * time.Second)
	if n := tick() - was; n != 0 {
		t.Errorf("%d segments of an old connection left direct after the app moved to a route", n)
	}
	if got := keep(20 * time.Second); got != "reset" {
		t.Errorf("the old connection: %q, want reset", got)
	}
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("b")})
	if r := probeNet(t, []string{"tcp:" + farHost + ":80"}); r["tcp:"+farHost+":80"] != "ok:b_"+farHost+":80" {
		t.Errorf("after moving to route b: %v", r)
	}
	next(t, b, "route b")
}

func TestRoutePorts(t *testing.T) {
	phase(t, "")
	resetNet(t)
	ctx := ctxFor(t, 4*time.Minute)
	if _, err := dev.NetRoutesSet(ctx, proto.NetRoutesSet{Routes: []proto.Route{{ID: "it", TCP: routeTCP, UDP: routeUDP, DNS: routeDNS2}}, Mitm: proto.Some(proto.Mitm{TCP: mitmTCP})}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.NetDnsSet(ctx, proto.NetDNSSet{Port: proto.Some(squatDNS)}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.NetIsolationSet(ctx, proto.IsolationSet{Ports: []int{sidecarAPI}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = dev.NetIsolationSet(ctxFor(t, 30*time.Second), proto.IsolationSet{Ports: []int{}}) })
	choose(t, proto.NetAppChoice{Package: chromePkg, Route: proto.Some("it")})
	var targets []string
	for _, p := range []int{routeTCP, routeUDP, routeDNS2, mitmTCP, squatDNS, sidecarAPI} {
		targets = append(targets, "bind-tcp:"+strconv.Itoa(p), "bind-udp:"+strconv.Itoa(p))
	}
	free := []string{"bind-tcp:17999", "bind-udp:17999"}
	r := probeNet(t, append(targets, free...))
	for _, x := range targets {
		if r[x] != "denied" {
			t.Errorf("app %s: %q, want denied", x, r[x])
		}
	}
	for _, x := range free {
		if r[x] != "bound" {
			t.Errorf("app %s: %q, want bound", x, r[x])
		}
	}
	serve := startNet(t, "serve-tcp:"+strconv.Itoa(routeTCP))
	time.Sleep(2 * time.Second)
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: "http://" + farHost + "/private"}); err != nil {
		t.Fatal(err)
	}
	if got := serve(30 * time.Second); got != "denied" {
		t.Errorf("an app on the route's port while the sidecar is down: %q, want denied", got)
	}
	for _, p := range []int{routeTCP, mitmTCP, sidecarAPI} {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			t.Errorf("the sidecar can't bind %d: %v", p, err)
			continue
		}
		_ = l.Close()
	}
}

func TestRouteProtocols(t *testing.T) {
	phase(t, "")
	resetNet(t)
	farRoute(t)
	up := sniff(t)
	ping := "ping:" + farPeer
	if r := probeNet(t, []string{ping}); !strings.HasPrefix(r[ping], "ok:") || up.toFar(unix.IPPROTO_ICMP) == 0 {
		t.Fatalf("a direct app's ping: %q, %d echoes on the uplink", r[ping], up.toFar(unix.IPPROTO_ICMP))
	}
	setRoutes(t, proto.Route{ID: "it", TCP: routeTCP, UDP: routeUDP})
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("it")})
	was := up.toFar(unix.IPPROTO_ICMP)
	six := "ping:2001:db8::1"
	r := probeNet(t, []string{ping, six})
	if r[ping] != "refused" || r[six] != "refused" {
		t.Errorf("a routed app's pings: %v, want refused", r)
	}
	if n := up.toFar(unix.IPPROTO_ICMP) - was; n != 0 {
		t.Errorf("%d echoes of a routed app on the uplink", n)
	}
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("direct")})
	if r := probeNet(t, []string{ping}); !strings.HasPrefix(r[ping], "ok:") {
		t.Errorf("ping after going direct: %q", r[ping])
	}
}
