package main

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestMoved(t *testing.T) {
	conn := func(uid uint32, proto byte, remote string) sock {
		return sock{uid: uid, proto: proto, local: netip.MustParseAddrPort("192.0.2.2:40000"), remote: netip.MustParseAddrPort(remote)}
	}
	state := func(s string) State {
		st, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102},{"id":"de","tcp":7103}],"mitm":{"tcp":8181},` + s + `}`))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	listener := conn(10123, tcp, "0.0.0.0:0")
	listener.listen = true
	home := conn(10123, tcp, "192.0.2.2:8080")
	home.home = true
	tests := []struct {
		name     string
		old, now string
		s        sock
		want     bool
	}{
		{"direct to a route", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"direct to a route, udp", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, udp, "192.0.2.9:443"), true},
		{"a sender while an app gets a route", `"uids":{},"senders":[10023]`, `"uids":{"10123":{"route":"pl"}},"senders":[10023]`, conn(10023, tcp, "192.0.2.9:22"), true},
		{"a sender held before", `"uids":{"10123":{"route":"pl"}},"senders":[10023]`, `"uids":{"10123":{"route":"de"}},"senders":[10023]`, conn(10023, tcp, "192.0.2.9:22"), false},
		{"another app", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10124, tcp, "192.0.2.9:22"), false},
		{"root", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(0, tcp, "192.0.2.9:22"), false},
		{"unchanged route", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"route":"pl"},"10124":{"route":"de"}}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"route to route", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"route":"de"}}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"route to direct", `"uids":{"10123":{"route":"pl"}}`, `"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"route to direct, udp", `"uids":{"10123":{"route":"pl"}}`, `"uids":{}`, conn(10123, udp, "192.0.2.9:443"), true},
		{"route to direct with mitm", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"mitm":true}}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"route to direct, the phone itself", `"uids":{"10123":{"route":"pl"}}`, `"uids":{}`, home, false},
		{"another app's route ends", `"uids":{"10123":{"route":"pl"}}`, `"uids":{}`, conn(10124, tcp, "192.0.2.9:22"), false},
		{"the default's route ends", `"default":{"route":"pl"},"uids":{}`, `"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"the default's route ends, listed as direct", `"default":{"route":"pl"},"uids":{"10123":{}}`, `"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"route to nothing", `"default":{"route":"pl"},"uids":{}`, `"default":{"reject":true},"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"direct to nothing", `"uids":{}`, `"default":{"reject":true},"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"nothing to nothing", `"default":{"reject":true},"uids":{}`, `"default":{"reject":true},"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"default to a route", `"uids":{}`, `"default":{"route":"pl"},"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"listed as the default was", `"default":{"route":"pl"},"uids":{}`, `"default":{"route":"pl"},"uids":{"10123":{"route":"pl"}}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"default changes, own choice doesn't", `"uids":{}`, `"default":{"route":"pl"},"uids":{"10123":{}}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"mitm on, its port", `"uids":{}`, `"uids":{"10123":{"mitm":true}}`, conn(10123, tcp, "192.0.2.9:443"), true},
		{"mitm on, quic", `"uids":{}`, `"uids":{"10123":{"mitm":true}}`, conn(10123, udp, "192.0.2.9:443"), true},
		{"mitm on, another port", `"uids":{}`, `"uids":{"10123":{"mitm":true}}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"mitm off", `"uids":{"10123":{"mitm":true}}`, `"uids":{}`, conn(10123, tcp, "192.0.2.9:443"), false},
		{"loopback", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, tcp, "127.0.0.1:8080"), false},
		{"listener", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, listener, false},
		{"unconnected udp", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, udp, "0.0.0.0:0"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := moved(state(tt.old), state(tt.now))(tt.s); got != tt.want {
				t.Fatalf("got %t", got)
			}
		})
	}
}

func TestApplyClosesMovedConnections(t *testing.T) {
	d, k := newDaemon(t)
	k.socks = []sock{
		{uid: 10123, proto: tcp, remote: netip.MustParseAddrPort("192.0.2.9:22")},
		{uid: 10124, proto: tcp, remote: netip.MustParseAddrPort("192.0.2.9:22")},
	}
	line := `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`
	call(t, d, line)
	if len(k.killed) != 1 || k.killed[0].uid != 10123 {
		t.Fatalf("closed %+v", k.killed)
	}
	call(t, d, line)
	if len(k.killed) != 1 {
		t.Fatalf("an unchanged state closed %+v", k.killed[1:])
	}
}

func TestSquatting(t *testing.T) {
	at := func(uid uint32, proto byte, port uint16, listen bool, remote string) sock {
		return sock{uid: uid, proto: proto, listen: listen, local: netip.AddrPortFrom(netip.IPv4Unspecified(), port), remote: netip.MustParseAddrPort(remote)}
	}
	for _, tt := range []struct {
		name string
		s    sock
		want bool
	}{
		{"app listener", at(10123, tcp, 7102, true, "0.0.0.0:0"), true},
		{"app udp", at(10123, udp, 7102, false, "0.0.0.0:0"), true},
		{"isolated process", at(99001, tcp, 7102, true, "0.0.0.0:0"), true},
		{"app client with that source port", at(10123, tcp, 7102, false, "192.0.2.9:443"), false},
		{"another port", at(10123, tcp, 7103, true, "0.0.0.0:0"), false},
		{"sidecar", at(0, tcp, 7102, true, "0.0.0.0:0"), false},
	} {
		if got := squatting([]int{5555, 7102})(tt.s); got != tt.want {
			t.Errorf("%s: %t", tt.name, got)
		}
	}
}

func TestPortListed(t *testing.T) {
	for _, tt := range []struct {
		list string
		port int
		want bool
	}{{"", 7102, false}, {"7102", 7102, true}, {"80,7100-7110\n", 7102, true}, {"80,7100-7101", 7102, false}} {
		if got := portListed(tt.list, tt.port); got != tt.want {
			t.Errorf("%q %d: %t", tt.list, tt.port, got)
		}
	}
}

func TestFailedApplyClosesNothing(t *testing.T) {
	d, k := newDaemon(t)
	k.socks = []sock{{uid: 10123, proto: tcp, remote: netip.MustParseAddrPort("192.0.2.9:22")}}
	line := `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`
	k.fail = errors.New("nft refused the batch")
	call(t, d, line)
	call(t, d, line)
	if len(k.killed) != 0 {
		t.Fatalf("closed %+v although the rules were not applied", k.killed)
	}
	k.fail = nil
	call(t, d, line)
	if len(k.killed) != 1 || k.killed[0].uid != 10123 {
		t.Fatalf("closed %+v once the rules applied", k.killed)
	}
}

func TestLeaving(t *testing.T) {
	state := func(s string) State {
		st, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102},{"id":"de","tcp":7103}],"mitm":{"tcp":8181},"dns":{"port":7053},` + s + `}`))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	for _, tt := range []struct {
		name, old, now string
		refused, free  []uint32
	}{
		{"nothing ends", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"route":"de"},"10124":{"route":"pl"}}`, nil, nil},
		{"the last route", `"uids":{"10123":{"route":"pl"},"10124":{"mitm":true}}`, `"uids":{"10124":{"mitm":true}}`, []uint32{10123}, []uint32{10124, 10125, 1010123}},
		{"one of two", `"uids":{"10123":{"route":"pl"},"10124":{"route":"de"}}`, `"uids":{"10123":{"dns":true},"10124":{"route":"de"}}`, []uint32{10123}, []uint32{10124, 10125}},
		{"the default", `"default":{"route":"pl"},"uids":{"10123":{},"10124":{"route":"de"}}`, `"uids":{"10126":{"dns":true}}`, []uint32{10124, 10125, 10126, 1010123}, []uint32{10123}},
		{"the default, for the dns listener", `"default":{"route":"pl"},"uids":{"10123":{"route":"de"}}`, `"default":{"dns":true},"uids":{"10123":{"route":"de"}}`, []uint32{10125}, []uint32{10123}},
		{"the default, for nothing", `"default":{"route":"pl"},"uids":{"10123":{}}`, `"default":{"reject":true},"uids":{"10123":{}}`, []uint32{10125}, []uint32{10123}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := state(tt.now)
			s, ends := leaving(state(tt.old), now)
			if ends != (len(tt.refused) > 0) {
				t.Fatalf("ends %t", ends)
			}
			refuses := func(uid uint32) bool {
				_, rejected := s.choice(uid)
				return rejected || slices.Contains(s.held(), uid)
			}
			for _, uid := range tt.refused {
				if !refuses(uid) {
					t.Errorf("uid %d is let through while its connections are closed", uid)
				}
			}
			for _, uid := range tt.free {
				if refuses(uid) {
					t.Errorf("uid %d is refused", uid)
				}
			}
			if ends && !s.routed() && (s.Default == nil || !s.Default.Reject) {
				t.Error("nobody is refused")
			}
			if len(now.ending) > 0 {
				t.Error("the state that stays is changed")
			}
		})
	}
}

func TestRouteEndClosesBeforeTheAppIsDirect(t *testing.T) {
	d, k := newDaemon(t)
	k.socks = []sock{{uid: 10123, proto: tcp, remote: netip.MustParseAddrPort("192.0.2.9:22")}}
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	k.applied, k.killed = nil, nil
	var refused bool
	k.closing = func() {
		text := k.applied[len(k.applied)-1].Text()
		refused = strings.Contains(text, "10123 : goto "+closedAll)
	}
	call(t, d, `{"method":"apply","params":{}}`)
	if !refused || len(k.killed) != 1 || len(k.applied) != 2 || !k.applied[1].empty() {
		t.Fatalf("refused %t while closing, closed %d, applied %d", refused, len(k.killed), len(k.applied))
	}
}
