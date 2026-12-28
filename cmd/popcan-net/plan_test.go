package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

const fullState = `{
  "routes": [
    {"id": "pl", "tcp": 7102, "udp": 7202, "dns": 7302, "proxy": "socks5://127.0.0.1:7301"},
    {"id": "de", "tcp": 7103, "dns": 7303},
    {"id": "us", "tcp": 7104}
  ],
  "mitm": {"tcp": 8181},
  "uids": {
    "10123": {"route": "pl"},
    "20123": {"route": "pl"},
    "10124": {"route": "de"},
    "10125": {"route": "us"},
    "10126": {"route": "direct", "mitm": true},
    "10127": {"route": "pl", "mitm": true},
    "10128": {"route": "de", "mitm": true},
    "10129": {"route": "direct"}
  }
}`

const dnsOnlyState = `{
  "routes": [{"id": "pl", "tcp": 7102, "udp": 7202}],
  "mitm": {"tcp": 8181},
  "dns": {"port": 7053, "resolver": true},
  "uids": {
    "10123": {"route": "pl"},
    "10130": {"route": "direct", "dns": true},
    "20130": {"route": "direct", "dns": true},
    "10131": {"route": "direct", "mitm": true, "dns": true}
  }
}`

const defaultState = `{
  "routes": [{"id": "pl", "tcp": 7102, "udp": 7202}, {"id": "de", "tcp": 7103, "dns": 7303}],
  "mitm": {"tcp": 8181},
  "dns": {"port": 7053},
  "default": {"route": "pl"},
  "uids": {
    "10026": {"route": "direct"},
    "10123": {"route": "pl"},
    "10124": {"route": "de"},
    "10125": {"route": "direct", "mitm": true},
    "10126": {"route": "direct", "dns": true}
  }
}`

const rejectState = `{
  "routes": [{"id": "pl", "tcp": 7102, "udp": 7202}],
  "default": {"reject": true},
  "uids": {"10026": {}, "10123": {"route": "pl"}}
}`

func TestRenderGolden(t *testing.T) {
	tests := []struct {
		golden string
		state  string
		caps   Caps
	}{
		{"full.nft", fullState, Caps{Redirect: true, TProxy: true, IPv6: true}},
		{"ipv4-only.nft", fullState, Caps{Redirect: true, TProxy: true}},
		{"no-tproxy.nft", fullState, Caps{Redirect: true, IPv6: true}},
		{"no-redirect.nft", fullState, Caps{}},
		{"dns.nft", dnsOnlyState, Caps{Redirect: true, TProxy: true, IPv6: true}},
		{"dns-ipv4-only.nft", dnsOnlyState, Caps{Redirect: true, TProxy: true}},
		{"resolver-routes.nft", resolverState, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"default-route.nft", defaultState, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"default-dns-mode.nft", strings.Replace(defaultState, `"route": "pl"},
  "uids"`, `"route": "de", "mitm": true},
  "uids"`, 1), Caps{Redirect: true, IPv6: true}},
		{"zones.nft", resolverState, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true, Zones: true}},
		{"led.nft", resolverState, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true, Led: true}},
		{"led-default.nft", defaultState, Caps{Redirect: true, TProxy: true, DNS: true, Led: true}},
		{"led-dns.nft", `{"dns":{"port":7053},"uids":{"10123":{"dns":true}}}`, Caps{Redirect: true, IPv6: true, DNS: true, Led: true}},
		{"default-reject.nft", rejectState, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"default-dns.nft", `{"dns":{"port":7053},"default":{"dns":true},"uids":{"10123":{"dns":true},"10124":{}}}`, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"senders-routed.nft", `{"routes":[{"id":"pl","tcp":7102,"udp":7202,"dns":7302},{"id":"de","tcp":7103,"dns":7303}],"default":{"route":"pl"},"uids":{"10023":{"route":"de"},"10024":{"route":"pl"}},"senders":[10023,10024]}`, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"senders.nft", `{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"mitm":{"tcp":8181},"dns":{"port":7053},"default":{"dns":true},"uids":{"10023":{"mitm":true,"dns":true},"10123":{"route":"pl"}},"senders":[10023]}`, Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}},
		{"one-route.nft", `{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"uids":{"10123":{"route":"pl"}}}`, Caps{Redirect: true, TProxy: true}},
	}
	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			s, err := decodeState([]byte(tt.state))
			if err != nil {
				t.Fatal(err)
			}
			got := compile(s, tt.caps).Text()
			path := filepath.Join("testdata", tt.golden)
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Fatalf("%s differs; run go test ./cmd/popcan-net -update\n%s", path, got)
			}
		})
	}
}

func TestCompileProperties(t *testing.T) {
	s, err := decodeState([]byte(fullState))
	if err != nil {
		t.Fatal(err)
	}
	all := Caps{Redirect: true, TProxy: true, IPv6: true}
	rs := compile(s, all)
	chains := map[string]chain{}
	for _, c := range rs.Chains {
		if _, dup := chains[c.name]; dup {
			t.Fatalf("chain %s twice", c.name)
		}
		chains[c.name] = c
	}
	for _, m := range rs.Maps {
		for _, e := range m.elements {
			if e.chain == "" {
				t.Errorf("map %s: uid %d accepted without a default", m.name, e.uid)
				continue
			}
			if _, ok := chains[e.chain]; !ok {
				t.Errorf("map %s: uid %d jumps to missing chain %s", m.name, e.uid, e.chain)
			}
			if e.uid == 10129 {
				t.Errorf("direct uid 10129 is steered by %s", m.name)
			}
		}
	}
	for _, c := range rs.Chains {
		for _, r := range c.rules {
			for _, st := range r {
				if st.op == opJump {
					if _, ok := chains[st.s]; !ok {
						t.Errorf("chain %s jumps to missing %s", c.name, st.s)
					}
				}
			}
		}
	}
	if !rs.Policy {
		t.Error("tproxy routes without policy routing")
	}
	if compile(State{}, all).Text() != "" || !compile(State{Routes: s.Routes}, all).empty() {
		t.Error("nothing steered still renders a table")
	}
	if compile(s, Caps{Redirect: true}).Policy {
		t.Error("policy routing without tproxy")
	}
	text := compile(s, Caps{}).Text()
	if strings.Contains(text, "redirect to") || strings.Contains(text, "tproxy") {
		t.Error("redirect or tproxy rendered without the capability")
	}
}

func TestCompileDNSOnly(t *testing.T) {
	s, err := decodeState([]byte(`{"dns":{"port":7053},"uids":{"10130":{"dns":true},"20130":{"dns":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	rs := compile(s, Caps{Redirect: true, TProxy: true, IPv6: true})
	if p, _ := rs.prog(progDNS); rs.routed() || rs.Policy || rs.DNS == nil || !slices.Equal(p.UIDs, []uint32{10130, 20130}) || p.Tagged {
		t.Fatalf("dns-only uids: routed %t, dns %+v, prog %+v", rs.routed(), rs.DNS, p)
	}
	text := rs.Text()
	for _, want := range []string{"table ip popcan_dns", "table ip6 popcan_dns", "{ 10130, 20130 }", `th dport 53 xt match "bpf" @dns redirect to :7053`, `th dport 853 xt match "bpf" @dns reject with tcp reset`} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "popcan_route") {
		t.Errorf("dns-only uids render the route table:\n%s", text)
	}
	if compile(State{DNS: s.DNS, UIDs: map[uint32]Choice{}}, Caps{Redirect: true}).DNS != nil {
		t.Error("a dns listener nobody uses renders rules")
	}
	if rs := compile(State{DNS: &DNS{Port: 7053, Resolver: true}}, Caps{Redirect: true}); rs.DNS == nil || rs.routed() {
		t.Errorf("resolver coverage alone: %+v", rs.DNS)
	} else if p, _ := rs.prog(progDNS); !slices.Equal(p.UIDs, []uint32{aidDNS}) || !p.Tagged {
		t.Errorf("resolver coverage alone: %+v", p)
	}
	if v6 := compile(s, Caps{Redirect: true}).DNS.V6; len(v6) != 1 || !strings.Contains(fmt.Sprint(v6[0].rules), fmt.Sprint(stmt{op: opRejectPort, n: 6})) {
		t.Errorf("ipv6 dns without ipv6 nat is not rejected: %v", v6)
	}
	if !slices.Contains(listenerPorts(s), 7053) {
		t.Error("the dns listener port is not guarded")
	}
}

const resolverState = `{
  "routes": [
    {"id": "pl", "tcp": 7102, "udp": 7202},
    {"id": "de", "tcp": 7103, "dns": 7303},
    {"id": "us", "tcp": 7104},
    {"id": "fr", "tcp": 7105, "udp": 7205}
  ],
  "mitm": {"tcp": 8181},
  "dns": {"port": 7053},
  "uids": {
    "10123": {"route": "pl"},
    "20123": {"route": "pl"},
    "10124": {"route": "de", "mitm": true},
    "10125": {"route": "us"},
    "10130": {"route": "direct", "dns": true},
    "10131": {"route": "direct", "mitm": true}
  }
}`

func TestOwnersWithoutTags(t *testing.T) {
	s, err := decodeState([]byte(resolverState))
	if err != nil {
		t.Fatal(err)
	}
	caps := Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}
	want := compile(s, caps).Text()
	caps.DNS, caps.Owners = false, true
	if got := compile(s, caps).Text(); got != want {
		t.Error("before netd's map of tags is there the owners of routes are matched otherwise")
	}
}

func TestCompileResolverRoutes(t *testing.T) {
	s, err := decodeState([]byte(resolverState))
	if err != nil {
		t.Fatal(err)
	}
	caps := Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true}
	rs := compile(s, caps)
	want := map[string][]uint32{progDNS: {10130}, routeProg("pl"): {10123, 20123}, routeProg("de"): {10124}, routeProg("us"): {10125}, progLeak: {aidMedia, aidDNS}, progOthers: nil, progApps: nil}
	if len(rs.Progs) != len(want) {
		t.Fatalf("programs %+v", rs.Progs)
	}
	for name, uids := range want {
		if p, ok := rs.prog(name); !ok || !slices.Equal(p.UIDs, uids) || p.Tagged {
			t.Errorf("program %s: %+v", name, p)
		}
	}
	if _, ok := rs.prog(routeProg("fr")); ok {
		t.Error("a route nobody uses has a program")
	}
	text := rs.Text()
	for _, w := range []string{
		`meta l4proto udp th dport 53 xt match "bpf" @route_pl jump r_pl_udp`,
		`meta l4proto tcp th dport 53 xt match "bpf" @route_pl jump r_pl_tcp`,
		`meta l4proto udp th dport 53 xt match "bpf" @route_de jump r_de_dns`,
		`meta l4proto udp th dport 53 xt match "bpf" @route_us jump r_us_udp`,
		`meta l4proto udp th dport 853 xt match "bpf" @resolver reject`,
		`meta l4proto tcp th dport 53 xt match "bpf" @resolver reject with tcp reset`,
	} {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in\n%s", w, text)
		}
	}
	s.DNS.Resolver = true
	rs = compile(s, caps)
	if p, _ := rs.prog(progLeak); !slices.Equal(p.UIDs, []uint32{aidMedia}) || p.Rest || !p.Isolated {
		t.Errorf("resolver lookups rejected while the dns listener takes them: %+v", p)
	}
	if p, _ := rs.prog(progDNS); !p.Tagged || !slices.Equal(p.UIDs, []uint32{aidDNS, 10130}) {
		t.Errorf("dns program with all: %+v", p)
	}
	caps.DNS = false
	rs = compile(s, caps)
	for _, p := range rs.Progs {
		if p.Name != progDNS {
			t.Errorf("program %s without xt_bpf", p.Name)
		}
	}
	direct, _ := decodeState([]byte(`{"routes":[],"mitm":{"tcp":8181},"uids":{"10131":{"route":"direct","mitm":true}}}`))
	if rs := compile(direct, Caps{Redirect: true, DNS: true}); len(rs.Progs) != 1 || rs.Progs[0].Name != progApps {
		t.Errorf("mitm on direct apps rejects resolver lookups: %+v", rs.Progs)
	}
}

func TestCompileDeterministic(t *testing.T) {
	s, err := decodeState([]byte(fullState))
	if err != nil {
		t.Fatal(err)
	}
	want := compile(s, Caps{Redirect: true, TProxy: true, IPv6: true}).Text()
	for range 20 {
		again, _ := decodeState([]byte(fullState))
		if got := compile(again, Caps{Redirect: true, TProxy: true, IPv6: true}).Text(); got != want {
			t.Fatal("render depends on map order")
		}
	}
}

func TestCompileZones(t *testing.T) {
	s, err := decodeState([]byte(resolverState))
	if err != nil {
		t.Fatal(err)
	}
	caps := Caps{Redirect: true, TProxy: true, IPv6: true, DNS: true, Zones: true}
	text := compile(s, caps).Text()
	for want, n := range map[string]int{
		`th dport 53 xt match "bpf" @route_de ct zone set 7303`: 1,
		`th dport 53 xt match "bpf" @dns ct zone set 7053`:      2,
		`th sport 7303 ct zone set 7303 accept`:                 1,
		`@route_pl ct zone set`:                                 0,
		"\t\t" + `xt match "bpf" @route_pl goto closed`:         1,
	} {
		if got := strings.Count(text, want); got != n {
			t.Errorf("%q %d times, want %d in\n%s", want, got, n, text)
		}
	}
	caps.DNS, s.DNS = false, nil
	for uid, c := range s.UIDs {
		c.DNS = false
		s.UIDs[uid] = c
	}
	if text := compile(s, caps).Text(); strings.Contains(text, "ct zone") {
		t.Errorf("zones without the owner match:\n%s", text)
	}
	shared, err := decodeState([]byte(`{"routes":[{"id":"a","tcp":7102,"dns":7303},{"id":"b","tcp":7103,"dns":7303}],"uids":{"10123":{"route":"a"},"10124":{"route":"b"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if text := compile(shared, Caps{Redirect: true, DNS: true, Zones: true}).Text(); strings.Count(text, "th sport 7303") != 1 || strings.Count(text, "dport 53 xt match \"bpf\" @route_") < 4 {
		t.Errorf("two routes on one listener:\n%s", text)
	}
}
