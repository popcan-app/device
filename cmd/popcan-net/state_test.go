package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestDecodeState(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		uids    int
		ports   []int
		wantErr string
	}{
		{name: "empty", in: `{}`},
		{name: "route and uid", in: `{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"uids":{"10123":{"route":"pl"}}}`, uids: 1},
		{name: "direct without mitm is dropped", in: `{"uids":{"10123":{"route":"direct"},"10124":{}}}`},
		{name: "mitm defaults", in: `{"mitm":{"tcp":8181},"uids":{"10123":{"route":"direct","mitm":true}}}`, uids: 1, ports: []int{80, 443}},
		{name: "mitm ports sorted and unique", in: `{"mitm":{"tcp":8181,"ports":[8443,443,443]}}`, ports: []int{443, 8443}},
		{name: "sdk sandbox uid", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"20123":{"route":"a"}}}`, uids: 1},
		{name: "system uid", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"1000":{"route":"a"}}}`, wantErr: "not an app uid"},
		{name: "root uid", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"0":{"route":"a"}}}`, wantErr: "not an app uid"},
		{name: "isolated uid", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"99000":{"route":"a"}}}`, wantErr: "not an app uid"},
		{name: "second user", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"1010123":{"route":"a"}}}`, uids: 1},
		{name: "second user system", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"101000":{"route":"a"}}}`, wantErr: "not an app uid"},
		{name: "user out of range", in: `{"routes":[{"id":"a","tcp":1}],"uids":{"100010123":{"route":"a"}}}`, wantErr: "not an app uid"},
		{name: "uid with sign", in: `{"uids":{"+10123":{"route":"direct","mitm":false}}}`, wantErr: "not a number"},
		{name: "uid with leading zero", in: `{"uids":{"010123":{}}}`, wantErr: "not a number"},
		{name: "dns only", in: `{"dns":{"port":7053},"uids":{"10123":{"dns":true},"20123":{"route":"direct","dns":true},"10124":{"dns":false}}}`, uids: 2},
		{name: "dns with mitm", in: `{"mitm":{"tcp":8181},"dns":{"port":7053},"uids":{"10123":{"mitm":true,"dns":true}}}`, uids: 1},
		{name: "dns without listener", in: `{"uids":{"10123":{"dns":true}}}`, wantErr: "dns without"},
		{name: "dns on a route", in: `{"routes":[{"id":"a","tcp":1}],"dns":{"port":7053},"uids":{"10123":{"route":"a","dns":true}}}`, wantErr: "carries its own dns"},
		{name: "dns for the resolver only", in: `{"dns":{"port":7053,"resolver":true}}`},
		{name: "dns port zero", in: `{"dns":{"port":0}}`, wantErr: "dns: port"},
		{name: "dns port too big", in: `{"dns":{"port":65536}}`, wantErr: "dns: port"},
		{name: "unknown route", in: `{"uids":{"10123":{"route":"pl"}}}`, wantErr: "no route pl"},
		{name: "mitm without listener", in: `{"uids":{"10123":{"mitm":true}}}`, wantErr: "mitm without"},
		{name: "route named direct", in: `{"routes":[{"id":"direct","tcp":1}]}`, wantErr: "route id"},
		{name: "route id upper case", in: `{"routes":[{"id":"PL","tcp":1}]}`, wantErr: "route id"},
		{name: "route id too long", in: `{"routes":[{"id":"` + strings.Repeat("a", 33) + `","tcp":1}]}`, wantErr: "route id"},
		{name: "duplicate route", in: `{"routes":[{"id":"a","tcp":1},{"id":"a","tcp":2}]}`, wantErr: "twice"},
		{name: "missing tcp port", in: `{"routes":[{"id":"a","udp":1}]}`, wantErr: "ports"},
		{name: "port too big", in: `{"routes":[{"id":"a","tcp":65536}]}`, wantErr: "ports"},
		{name: "negative udp", in: `{"routes":[{"id":"a","tcp":1,"udp":-1}]}`, wantErr: "ports"},
		{name: "proxy with newline", in: `{"routes":[{"id":"a","tcp":1,"proxy":"socks5://x\n"}]}`, wantErr: "proxy"},
		{name: "quic other than reject", in: `{"mitm":{"tcp":1,"quic":"allow"}}`, wantErr: "quic"},
		{name: "empty mitm ports", in: `{"mitm":{"tcp":1,"ports":[]}}`, wantErr: "ports"},
		{name: "unknown field", in: `{"routes":[],"default":"pl"}`, wantErr: "not a state"},
		{name: "not json", in: `[`, wantErr: "not a state"},
		{name: "too many routes", in: `{"routes":[` + strings.Repeat(`{"id":"a","tcp":1},`, 16) + `{"id":"b","tcp":1}]}`, wantErr: "more than 16 routes"},
		{name: "too large", in: `{"routes":[],"x":"` + strings.Repeat("a", maxStateSize) + `"}`, wantErr: "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := decodeState([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !errors.Is(err, errState) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(s.UIDs) != tt.uids {
				t.Errorf("uids = %d, want %d", len(s.UIDs), tt.uids)
			}
			if tt.ports != nil && (s.Mitm == nil || !equalInts(s.Mitm.Ports, tt.ports)) {
				t.Errorf("mitm = %+v, want ports %v", s.Mitm, tt.ports)
			}
		})
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestStateRoundTrip(t *testing.T) {
	in := `{"routes":[{"id":"pl","tcp":7102,"udp":7202,"dns":7302,"proxy":"socks5://127.0.0.1:7301"}],"mitm":{"tcp":8181},"dns":{"port":7053},"uids":{"10123":{"route":"pl","mitm":true},"10200":{"route":"pl"},"10201":{"route":"direct","dns":true}}}`
	s, err := decodeState([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.encode()
	if err != nil {
		t.Fatal(err)
	}
	again, err := decodeState(b)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := again.encode()
	if string(b) != string(b2) {
		t.Fatalf("not stable:\n%s\n%s", b, b2)
	}
}

func FuzzDecodeState(f *testing.F) {
	f.Add(`{}`)
	f.Add(`{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"mitm":{"tcp":8181},"uids":{"10123":{"route":"pl","mitm":true}}}`)
	f.Add(`{"uids":{"4294967296":{}}}`)
	f.Add(`{"mitm":{"tcp":8181},"dns":{"port":7053},"uids":{"10123":{"dns":true},"10124":{"mitm":true,"dns":true}}}`)
	f.Fuzz(func(t *testing.T, in string) {
		s, err := decodeState([]byte(in))
		if err != nil {
			return
		}
		for u, c := range s.UIDs {
			if !isAppOrSandboxUID(u) {
				t.Fatalf("uid %d accepted", u)
			}
			if _, ok := s.route(c.Route); !ok && c.Route != direct {
				t.Fatalf("route %q accepted", c.Route)
			}
			if c.DNS && (s.DNS == nil || c.Route != direct) {
				t.Fatalf("dns choice %+v accepted with listener %+v", c, s.DNS)
			}
		}
		_ = compile(s, Caps{Redirect: true, TProxy: true, IPv6: true}).Text()
	})
}

func TestRouteNumbers(t *testing.T) {
	state := func(from, to int) State {
		var s State
		for i := from; i < to; i++ {
			s.Routes = append(s.Routes, Route{ID: "r" + strconv.Itoa(i)})
		}
		return s
	}
	check := func(s State) map[string]int {
		t.Helper()
		by, seen := map[string]int{}, map[int]bool{}
		for _, r := range s.Routes {
			if r.number < 1 || r.number > ctMarkMask/ctMarkStep || seen[r.number] {
				t.Fatalf("numbers %+v", s.Routes)
			}
			by[r.ID], seen[r.number] = r.number, true
		}
		return by
	}
	first := numbered(state(0, 3))
	was := check(first)
	next := numbered(state(1, 5), first)
	is := check(next)
	if is["r1"] != was["r1"] || is["r2"] != was["r2"] || is["r3"] == was["r0"] || is["r4"] == was["r0"] {
		t.Errorf("first %v, then %v", was, is)
	}
	check(numbered(state(100, 100+maxRoutes), numbered(state(0, maxRoutes))))
	check(numbered(state(100, 100+maxRoutes), numbered(state(0, maxRoutes)), numbered(state(50, 50+maxRoutes))))
}
