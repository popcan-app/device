package main

import (
	"fmt"
	"strings"
)

const (
	tableName  = "popcan_route"
	markBit    = 0x20000000
	ctMarkMask = 0x1f000000
	ctMarkStep = 0x01000000
	rulePref   = 9600
	routeTable = 9600
)

type Caps struct {
	Redirect bool `json:"redirect"`
	TProxy   bool `json:"tproxy"`
	IPv6     bool `json:"ipv6"`
}

type op int

const (
	opNfproto op = iota
	opL4proto
	opDport
	opDportNot
	opIifLo
	opOifLo
	opOifNotLo
	opMarkBit
	opCtMark
	opSkuid
	opVmap
	opRedirect
	opTProxy4
	opTProxy6
	opSetCtMark
	opSetMarkBit
	opReject
	opRejectTCP
	opAccept
	opDrop
	opJump
)

const (
	v4   = 4
	v6   = 6
	tcp  = 6
	udp  = 17
	hNat = "nat"
	hMgl = "route"
	hFlt = "filter"
)

type stmt struct {
	op op
	n  uint32
	s  string
}

type rule []stmt

type chain struct {
	name     string
	kind     string
	hook     string
	priority int
	rules    []rule
}

type vmap struct {
	name     string
	elements []element
}

type element struct {
	uid   uint32
	chain string
}

type Ruleset struct {
	Maps   []vmap
	Chains []chain
	Policy bool
	IPv6   bool
}

func (r Ruleset) empty() bool { return len(r.Chains) == 0 }

type udpMode int

const (
	udpReject udpMode = iota
	udpDNS
	udpTProxy
)

func (c Caps) udpMode(r Route) udpMode {
	switch {
	case c.TProxy && r.UDP != 0:
		return udpTProxy
	case r.DNS != 0:
		return udpDNS
	default:
		return udpReject
	}
}

func redirect(caps Caps, port int, pre ...stmt) []rule {
	if !caps.Redirect {
		return []rule{append(append(rule{}, pre...), stmt{op: opRejectTCP})}
	}
	out := []rule{append(append(rule{}, pre...), stmt{op: opNfproto, n: v4}, stmt{op: opRedirect, n: uint32(port)})}
	if caps.IPv6 {
		out = append(out, append(append(rule{}, pre...), stmt{op: opNfproto, n: v6}, stmt{op: opRedirect, n: uint32(port)}))
	} else {
		out = append(out, append(append(rule{}, pre...), stmt{op: opNfproto, n: v6}, stmt{op: opReject}))
	}
	return out
}

func routeChain(id, proto string) string { return "r_" + id + "_" + proto }
func mitmChain(route, proto string) string {
	return "m_" + route + "_" + proto
}

func compile(s State, caps Caps) Ruleset {
	if len(s.UIDs) == 0 {
		return Ruleset{}
	}
	rs := Ruleset{IPv6: caps.IPv6}
	natOut := chain{name: "nat_out", kind: hNat, hook: "output", priority: -100, rules: []rule{
		{{op: opOifLo}, {op: opAccept}},
		{{op: opL4proto, n: tcp}, {op: opVmap, s: "tcp_policy"}},
		{{op: opL4proto, n: udp}, {op: opDport, n: 53}, {op: opVmap, s: "dns_policy"}},
	}}
	mangleOut := chain{name: "mangle_out", kind: hMgl, hook: "output", priority: -150, rules: []rule{
		{{op: opOifLo}, {op: opAccept}},
		{{op: opL4proto, n: udp}, {op: opVmap, s: "udp_policy"}},
	}}
	pre := chain{name: "pre", kind: hFlt, hook: "prerouting", priority: -150}
	var routes []chain
	for i, r := range s.Routes {
		mark := uint32(i+1) * ctMarkStep
		var t chain
		t.name, t.kind = routeChain(r.ID, "tcp"), hNat
		mode := caps.udpMode(r)
		if mode == udpDNS {
			t.rules = append(t.rules, redirect(caps, r.DNS, stmt{op: opL4proto, n: tcp}, stmt{op: opDport, n: 53})...)
		}
		t.rules = append(t.rules, redirect(caps, r.TCP)...)
		routes = append(routes, t)
		u := chain{name: routeChain(r.ID, "udp"), kind: hMgl}
		switch mode {
		case udpTProxy:
			if !caps.IPv6 {
				u.rules = append(u.rules, rule{{op: opNfproto, n: v6}, {op: opReject}})
			}
			u.rules = append(u.rules, rule{{op: opSetCtMark, n: mark}, {op: opSetMarkBit}})
			match := rule{{op: opIifLo}, {op: opMarkBit}, {op: opCtMark, n: mark}}
			pre.rules = append(pre.rules, append(append(rule{}, match...), stmt{op: opNfproto, n: v4}, stmt{op: opL4proto, n: udp}, stmt{op: opTProxy4, n: uint32(r.UDP)}, stmt{op: opAccept}))
			if caps.IPv6 {
				pre.rules = append(pre.rules, append(append(rule{}, match...), stmt{op: opNfproto, n: v6}, stmt{op: opL4proto, n: udp}, stmt{op: opTProxy6, n: uint32(r.UDP)}, stmt{op: opAccept}))
			}
			rs.Policy = true
		case udpDNS:
			u.rules = append(u.rules, rule{{op: opDportNot, n: 53}, {op: opReject}})
			routes = append(routes, chain{name: routeChain(r.ID, "dns"), kind: hNat, rules: redirect(caps, r.DNS)})
		default:
			u.rules = append(u.rules, rule{{op: opReject}})
		}
		routes = append(routes, u)
	}
	if m := s.Mitm; m != nil {
		targets := []string{direct}
		for _, r := range s.Routes {
			targets = append(targets, r.ID)
		}
		for _, id := range targets {
			t := chain{name: mitmChain(id, "tcp"), kind: hNat}
			for _, p := range m.Ports {
				t.rules = append(t.rules, redirect(caps, m.TCP, stmt{op: opL4proto, n: tcp}, stmt{op: opDport, n: uint32(p)})...)
			}
			u := chain{name: mitmChain(id, "udp"), kind: hMgl, rules: []rule{{{op: opDport, n: 443}, {op: opReject}}}}
			if id != direct {
				t.rules = append(t.rules, rule{{op: opJump, s: routeChain(id, "tcp")}})
				u.rules = append(u.rules, rule{{op: opJump, s: routeChain(id, "udp")}})
			}
			routes = append(routes, t, u)
		}
	}
	tcpMap := vmap{name: "tcp_policy"}
	udpMap := vmap{name: "udp_policy"}
	dnsMap := vmap{name: "dns_policy"}
	for _, uid := range s.sortedUIDs() {
		c := s.UIDs[uid]
		if c.Mitm {
			tcpMap.elements = append(tcpMap.elements, element{uid, mitmChain(c.Route, "tcp")})
			udpMap.elements = append(udpMap.elements, element{uid, mitmChain(c.Route, "udp")})
		} else {
			tcpMap.elements = append(tcpMap.elements, element{uid, routeChain(c.Route, "tcp")})
			udpMap.elements = append(udpMap.elements, element{uid, routeChain(c.Route, "udp")})
		}
		if r, ok := s.route(c.Route); ok && caps.udpMode(r) == udpDNS {
			dnsMap.elements = append(dnsMap.elements, element{uid, routeChain(r.ID, "dns")})
		}
	}
	rs.Maps = []vmap{tcpMap, udpMap, dnsMap}
	rs.Chains = append(rs.Chains, natOut, mangleOut)
	if rs.Policy {
		post := chain{name: "post", kind: hFlt, hook: "postrouting", priority: 0, rules: []rule{
			{{op: opMarkBit}, {op: opOifNotLo}, {op: opDrop}},
		}}
		rs.Chains = append(rs.Chains, pre, post)
	}
	rs.Chains = append(rs.Chains, routes...)
	return rs
}

func (s stmt) String() string {
	switch s.op {
	case opNfproto:
		if s.n == v6 {
			return "meta nfproto ipv6"
		}
		return "meta nfproto ipv4"
	case opL4proto:
		if s.n == tcp {
			return "meta l4proto tcp"
		}
		return "meta l4proto udp"
	case opDport:
		return fmt.Sprintf("th dport %d", s.n)
	case opDportNot:
		return fmt.Sprintf("th dport != %d", s.n)
	case opIifLo:
		return `iifname "lo"`
	case opOifLo:
		return `oifname "lo"`
	case opOifNotLo:
		return `oifname != "lo"`
	case opMarkBit:
		return fmt.Sprintf("meta mark & 0x%08x == 0x%08x", markBit, markBit)
	case opCtMark:
		return fmt.Sprintf("ct mark & 0x%08x == 0x%08x", ctMarkMask, s.n)
	case opSkuid:
		return fmt.Sprintf("meta skuid %d", s.n)
	case opVmap:
		return "meta skuid vmap @" + s.s
	case opRedirect:
		return fmt.Sprintf("redirect to :%d", s.n)
	case opTProxy4:
		return fmt.Sprintf("tproxy ip to 127.0.0.1:%d", s.n)
	case opTProxy6:
		return fmt.Sprintf("tproxy ip6 to [::1]:%d", s.n)
	case opSetCtMark:
		return fmt.Sprintf("ct mark set ct mark & 0x%08x | 0x%08x", ^uint32(ctMarkMask), s.n)
	case opSetMarkBit:
		return fmt.Sprintf("meta mark set meta mark | 0x%08x", markBit)
	case opReject:
		return "reject"
	case opRejectTCP:
		return "reject with tcp reset"
	case opAccept:
		return "accept"
	case opDrop:
		return "drop"
	case opJump:
		return "jump " + s.s
	}
	return "?"
}

func (r Ruleset) Text() string {
	if r.empty() {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", tableName)
	for _, m := range r.Maps {
		fmt.Fprintf(&b, "\tmap %s {\n\t\ttype uid : verdict\n", m.name)
		if len(m.elements) > 0 {
			b.WriteString("\t\telements = {")
			for i, e := range m.elements {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "\n\t\t\t%d : jump %s", e.uid, e.chain)
			}
			b.WriteString("\n\t\t}\n")
		}
		b.WriteString("\t}\n")
	}
	for _, c := range r.Chains {
		fmt.Fprintf(&b, "\tchain %s {\n", c.name)
		if c.hook != "" {
			fmt.Fprintf(&b, "\t\ttype %s hook %s priority %d; policy accept;\n", c.kind, c.hook, c.priority)
		}
		for _, rl := range c.rules {
			parts := make([]string, len(rl))
			for i, s := range rl {
				parts[i] = s.String()
			}
			fmt.Fprintf(&b, "\t\t%s\n", strings.Join(parts, " "))
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("}\n")
	if r.Policy {
		fmt.Fprintf(&b, "ip rule fwmark 0x%08x/0x%08x lookup %d pref %d\n", markBit, markBit, routeTable, rulePref)
		fmt.Fprintf(&b, "ip route local 0.0.0.0/0 dev lo table %d\n", routeTable)
		if r.IPv6 {
			fmt.Fprintf(&b, "ip -6 rule fwmark 0x%08x/0x%08x lookup %d pref %d\n", markBit, markBit, routeTable, rulePref)
			fmt.Fprintf(&b, "ip -6 route local ::/0 dev lo table %d\n", routeTable)
		}
	}
	return b.String()
}
