package main

import (
	"net/netip"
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
	tests := []struct {
		name     string
		old, now string
		s        sock
		want     bool
	}{
		{"direct to a route", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"direct to a route, udp", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10123, udp, "192.0.2.9:443"), true},
		{"another app", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(10124, tcp, "192.0.2.9:22"), false},
		{"root", `"uids":{}`, `"uids":{"10123":{"route":"pl"}}`, conn(0, tcp, "192.0.2.9:22"), false},
		{"unchanged route", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"route":"pl"},"10124":{"route":"de"}}`, conn(10123, tcp, "192.0.2.9:22"), false},
		{"route to route", `"uids":{"10123":{"route":"pl"}}`, `"uids":{"10123":{"route":"de"}}`, conn(10123, tcp, "192.0.2.9:22"), true},
		{"route to direct", `"uids":{"10123":{"route":"pl"}}`, `"uids":{}`, conn(10123, tcp, "192.0.2.9:22"), false},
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
