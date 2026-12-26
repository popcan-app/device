//go:build it && linux

package it

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"golang.org/x/sys/unix"
)

type request struct {
	host  string
	owner proto.NetOwner
	err   error
}

func serveHTTP(t *testing.T, port int, dst netip.AddrPort) <-chan request {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan request, 16)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := request{host: r.Host}
		src, err := netip.ParseAddrPort(r.RemoteAddr)
		if err == nil {
			q.owner, err = owner(context.Background(), "tcp", src, dst)
		}
		q.err = err
		_, _ = io.WriteString(w, "route")
		select {
		case out <- q:
		default:
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return out
}

func TestDownloads(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureDownloadsByApp); err != nil {
		t.Fatal(err)
	}
	ctx := ctxFor(t, 8*time.Minute)
	resetNet(t)
	farRoute(t)
	up := sniff(t)
	s := &seen{names: map[string][]string{}}
	serveDNSTProxy(t, dnsRouteA, answerA, "a", s)
	got := serveHTTP(t, routeTCP, netip.AddrPortFrom(answerA, 80))
	setRoutes(t, proto.Route{ID: "a", TCP: routeTCP, UDP: dnsRouteA}, proto.Route{ID: "away", TCP: routeTCP2, UDP: routeUDP2})
	far := "download:http://" + farPeer + ":" + strconv.Itoa(farPort) + "/file"

	st := choose(t, proto.NetAppChoice{Package: chromePkg, Route: proto.Some("a")})
	if slices.ContainsFunc(st.Held, func(h proto.NetHeld) bool { return h.Package == "com.android.providers.downloads" }) {
		t.Errorf("downloads are held: %+v", st.Held)
	}
	direct := startNet(t, far)
	eventually(t, 25*time.Second, "a direct app's download on the uplink beside a routed app", func() bool { return up.toFar(unix.IPPROTO_TCP) > 0 })
	direct(40 * time.Second)

	routed := func(user int, ask func(target string) string) {
		t.Helper()
		var name, r string
		// Android stops and repeats the first job of a profile that has just started, later than the probe waits.
		for try := 0; try < 3 && r != "ok:route"; try++ {
			for len(got) > 0 {
				<-got
			}
			name = fresh("download-")
			r = ask("download:http://" + name + "/file")
		}
		if r != "ok:route" {
			t.Errorf("user %d: a routed app's download: %q", user, r)
		}
		if up.saw(name) || !s.has("a", name) {
			t.Errorf("user %d: its lookup: on the uplink %t, on the route %t", user, up.saw(name), s.has("a", name))
		}
		select {
		case q := <-got:
			if q.err != nil || q.host != name || q.owner.UID/100000 != user || !slices.Contains(q.owner.Packages, probePkg) || q.owner.Route != "a" {
				t.Errorf("user %d: the download at the listener: %+v", user, q)
			}
		default:
			t.Errorf("user %d: no download at the listener", user)
		}
	}
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("a")})
	routed(0, func(target string) string { return startNet(t, target)(40 * time.Second) })

	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("away")})
	was := up.toFar(unix.IPPROTO_TCP)
	if r := startNet(t, far)(40 * time.Second); strings.HasPrefix(r, "ok:") {
		t.Errorf("a download while the route has no listener: %q", r)
	}
	if n := up.toFar(unix.IPPROTO_TCP) - was; n != 0 {
		t.Errorf("%d segments of a download left while the route has no listener", n)
	}

	waiting := startNet(t, far)
	time.Sleep(6 * time.Second)
	freed := time.Now()
	was = up.toFar(unix.IPPROTO_TCP)
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("direct")})
	eventually(t, 12*time.Second, "the waiting download starts once its app is direct", func() bool { return up.toFar(unix.IPPROTO_TCP) > was })
	t.Logf("the waiting download started after %s", time.Since(freed))
	waiting(40 * time.Second)
	user := cloneProfile(t, "it-downloads", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	choose(t, proto.NetAppChoice{Package: probePkg, User: user, Route: proto.Some("a")})
	routed(user, func(target string) string {
		return strings.TrimPrefix(probeIn(t, user, url.Values{"net": {target}}, "net"), target+" ")
	})

	if _, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: user}); err != nil {
		t.Fatalf("profiles.remove: %v", err)
	}
	eventually(t, 90*time.Second, "the choices of a removed profile go with it", func() bool {
		st, err := dev.NetState(ctx)
		return err == nil && st.NewApps == "default" && !slices.ContainsFunc(st.Apps, func(a proto.NetApp) bool { return a.User == user })
	})
}

func TestRefusedDownloadWaits(t *testing.T) {
	phase(t, "")
	resetNet(t)
	farRoute(t)
	up := sniff(t)
	l, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(routeTCP))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var refused atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_ = c.(*net.TCPConn).SetLinger(0)
			_ = c.Close()
			refused.Add(1)
		}
	}()
	setRoutes(t, proto.Route{ID: "a", TCP: routeTCP, UDP: routeUDP})
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("a")})
	startNet(t, "patient:http://"+farPeer+":"+strconv.Itoa(farPort)+"/file")
	eventually(t, 20*time.Second, "a refused download", func() bool { return refused.Load() > 0 })
	for try := range 6 {
		time.Sleep(2 * time.Second)
		before := refused.Load()
		if _, err := dev.NetDownloadsRetry(ctxFor(t, time.Minute), proto.NetDownloadsRetry{UIDs: []int{probeUID}}); err != nil {
			t.Fatalf("net.downloads.retry: %v", err)
		}
		eventually(t, 10*time.Second, "try "+strconv.Itoa(try+2)+" of a refused download", func() bool { return refused.Load() > before })
	}
	_ = l.Close()
	for range 2 {
		time.Sleep(3 * time.Second)
		if _, err := dev.NetDownloadsRetry(ctxFor(t, time.Minute), proto.NetDownloadsRetry{UIDs: []int{probeUID}}); err != nil {
			t.Fatalf("net.downloads.retry while nobody listens: %v", err)
		}
	}
	was := up.toFar(unix.IPPROTO_TCP)
	time.Sleep(3 * time.Second)
	choose(t, proto.NetAppChoice{Package: probePkg, Route: proto.Some("direct")})
	eventually(t, 12*time.Second, "the refused download starts once its app is direct", func() bool { return up.toFar(unix.IPPROTO_TCP) > was })
}

func TestProfileRemovedOutsidePopcan(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 4*time.Minute)
	resetNet(t)
	setRoutes(t, proto.Route{ID: "a", TCP: routeTCP, UDP: routeUDP})
	user := cloneProfile(t, "it-removed", false)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	choose(t, proto.NetAppChoice{Package: probePkg, User: user, Route: proto.Some("a")})
	byHand(t, "remove-user", user)
	eventually(t, 90*time.Second, "the choices of a profile removed by Android go with it", func() bool {
		st, err := dev.NetState(ctx)
		return err == nil && st.NewApps == "default" && !slices.ContainsFunc(st.Apps, func(a proto.NetApp) bool { return a.User == user })
	})
}
