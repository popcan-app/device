package main

import (
	"flag"
	"os"
	"path/filepath"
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
