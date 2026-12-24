//go:build it && linux

package it

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestCloneRoutes(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 10*time.Minute)
	resetNet(t)
	routed, direct := cloneProfile(t, "it-net-routed", true), cloneProfile(t, "it-net-direct", true)
	for _, user := range []int{routed, direct} {
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
			t.Fatalf("profiles.install: %v", err)
		}
	}
	s := &seen{names: map[string][]string{}}
	serveDNSTProxy(t, dnsRouteA, answerA, "a", s)
	serveDNSTCP(t, dnsRouteTCP, answerA, "a", s)
	serveDNSUDP(t, dnsListener, answerListener, "listener", s)
	serveDNSTCP(t, dnsListener, answerListener, "listener", s)
	up := sniff(t)
	ask := func(user int, target string) string {
		t.Helper()
		return strings.TrimPrefix(probeIn(t, user, url.Values{"net": {target}}, "net"), target+" ")
	}
	setRoutes(t, proto.Route{ID: "a", TCP: dnsRouteTCP, UDP: dnsRouteA})
	st := choose(t, proto.NetAppChoice{Package: probePkg, User: routed, Route: proto.Some("a")}, proto.NetAppChoice{Package: probePkg, User: direct, Route: proto.Some("direct")})
	if !st.Available.DNS {
		t.Fatalf("available %+v", st.Available)
	}
	for _, steered := range []bool{false, true} {
		if steered {
			if _, err := dev.NetDnsSet(ctx, proto.NetDNSSet{Port: proto.Some(dnsListener)}); err != nil {
				t.Fatalf("net.dns.set: %v", err)
			}
		}
		name := fresh("clone-a-")
		if got := ask(routed, "dns:"+name); got != "ok:"+answerA.String() {
			t.Errorf("dns listener %t: a lookup of the routed clone: %q, want its route's answer", steered, got)
		}
		if up.saw(name) || s.has("listener", name) {
			t.Errorf("dns listener %t: a lookup of the routed clone: on the uplink %t, at the listener %t", steered, up.saw(name), s.has("listener", name))
		}
		name = fresh("clone-direct-")
		got := ask(direct, "dns:"+name)
		if steered && got != "ok:"+answerListener.String() || up.saw(name) == steered || s.has("a", name) {
			t.Errorf("dns listener %t: a lookup of the direct clone: %q, on the uplink %t, on the other clone's route %t", steered, got, up.saw(name), s.has("a", name))
		}
	}
}
