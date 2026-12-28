package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	tableName  = "popcan_route"
	keptTable  = "popcan_kept"
	markBit    = 0x20000000
	echoBit    = 0x40000000
	ctMarkMask = 0x1f000000
	ctMarkStep = 0x01000000
	rulePref   = 9600
	routeTable = 9600
	dnsTable   = "popcan_dns"
	dnsPrio    = -110
	closedPrio = -90
	zonePrio   = -210
	ledPrio    = -95
	echoPrio   = -150
	dotPort    = 853
	closedAll  = "closed"
	closedMitm = "closed_mitm"

	firstIsolatedUID = 90000
	lastIsolatedUID  = 99999
)

type Caps struct {
	Redirect bool `json:"redirect"`
	TProxy   bool `json:"tproxy"`
	IPv6     bool `json:"ipv6"`
	DNS      bool `json:"dns"`
	Zones    bool `json:"-"`
	Owners   bool `json:"-"`
	Led      bool `json:"led"`
	Timeout  bool `json:"timeout"`
}

// owners tells whether a program may match the owner of a packet. DNS also
// needs netd's map of tags, which is there only once netd has started.
func (c Caps) owners() bool { return c.DNS || c.Owners }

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
	opBPF
	opRejectPort
	opApps
	opIsolated
	opLocal
	opGoto
	opOwned
	opSport
	opAbout4
	opAbout6
	opSetZone
	opSYN
	opLed
	opNotHome
	opForeign
	opSetEcho
	opEcho
	opStrayReset
	opAnyApp
	opGroup4Not
	opGroup6
	opNeighbours
	opMLD2
	opMLD1
	opFromLoop4
	opFromLoop6
	opReply
	opAnyRoute
	opResumed
)

const (
	v4   = 4
	v6   = 6
	tcp  = 6
	udp  = 17
	icmp = 1
	icm6 = 58
	igmp = 2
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

func (e element) verdict() string {
	if e.chain == "" {
		return "accept"
	}
	return "goto " + e.chain
}

type Ruleset struct {
	Maps   []vmap
	Chains []chain
	Kept   []chain
	Policy bool
	IPv6   bool
	DNS    *DNSRules
	Progs  []Prog
}

type DNSRules struct {
	V4 []chain
	V6 []chain
}

// Prog matches the owners in UIDs; with Rest also every app uid in neither
// UIDs nor Except, with Isolated the isolated processes' uids. Others are the
// isolated processes of users 1 and up and every uid of users nobody guards,
// Unlisted the app uids of users 1 and up in neither UIDs nor Except.
type Prog struct {
	Name     string
	UIDs     []uint32
	Except   []uint32
	Rest     bool
	Isolated bool
	Others   bool
	Unlisted bool
	Tagged   bool
}

const (
	progDNS    = "dns"
	progLeak   = "resolver"
	progOthers = "others"
	progApps   = "apps"
)

func routeProg(id string) string { return "route_" + id }

func (r Ruleset) prog(name string) (Prog, bool) {
	for _, p := range r.Progs {
		if p.Name == name {
			return p, true
		}
	}
	return Prog{}, false
}

func (r Ruleset) routed() bool { return len(r.Chains) > 0 }

func (r Ruleset) redirects() bool {
	chains := r.Chains
	if r.DNS != nil {
		chains = slices.Concat(chains, r.DNS.V4, r.DNS.V6)
	}
	return slices.ContainsFunc(chains, func(c chain) bool {
		return slices.ContainsFunc(c.rules, func(rl rule) bool {
			return slices.ContainsFunc(rl, func(s stmt) bool { return s.op == opRedirect })
		})
	})
}

func (r Ruleset) empty() bool { return !r.routed() && r.DNS == nil }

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

func dnsRules(port int, caps Caps, six bool) []rule {
	fam := uint32(v4)
	if six {
		fam = v6
	}
	match := stmt{op: opBPF, s: progDNS}
	out := []rule{
		{{op: opOifLo}, {op: opAccept}},
		{{op: opL4proto, n: tcp}, {op: opDport, n: dotPort}, match, {op: opRejectTCP}},
		{{op: opL4proto, n: udp}, {op: opDport, n: dotPort}, match, {op: opRejectPort, n: fam}},
	}
	for _, p := range []uint32{tcp, udp} {
		r := rule{{op: opL4proto, n: p}, {op: opDport, n: 53}, match}
		switch {
		case caps.Redirect && (!six || caps.IPv6):
			r = append(r, stmt{op: opRedirect, n: uint32(port)})
		case p == tcp:
			r = append(r, stmt{op: opRejectTCP})
		default:
			r = append(r, stmt{op: opRejectPort, n: fam})
		}
		out = append(out, r)
	}
	return out
}

func dnsChains(port int, caps Caps, six bool) []chain {
	fam := uint32(v4)
	if six {
		fam = v6
	}
	out := []chain{{name: "out", kind: hNat, hook: "output", priority: dnsPrio, rules: dnsRules(port, caps, six)}}
	if !caps.Redirect || six && !caps.IPv6 {
		return out
	}
	match := stmt{op: opBPF, s: progDNS}
	if caps.Zones {
		rules := append(answersZone(port, fam), rule{{op: opOifLo}, {op: opAccept}}, lookupZone(match, port))
		out = append(out, chain{name: "zone", kind: hFlt, hook: "output", priority: zonePrio, rules: rules})
	}
	return append(out, chain{name: "closed", kind: hFlt, hook: "output", priority: closedPrio, rules: []rule{
		{{op: opOifLo}, {op: opAccept}},
		{{op: opLocal}, {op: opAccept}},
		{{op: opL4proto, n: tcp}, {op: opDport, n: 53}, match, {op: opRejectTCP}},
		{{op: opL4proto, n: udp}, {op: opDport, n: 53}, match, {op: opRejectPort, n: fam}},
	}})
}

// kept are the rules that outlive the last route, for the connections opened on
// it. Linux stops translating them when the last rule that needs it goes, so one
// stands behind an accept.
//
// What a listener sends an app arrives on lo in the name of the far end. When
// the app's socket is gone the kernel answers it, with a packet no app owns and
// often no conntrack entry translates. The answer takes over the mark
// (fwmark_reflect), so it is known where it is about to leave. A reset an app
// sends when its connection has no entry any more tells the far end nothing it
// could use, and may be about a connection of a route.
//
// A listener's own answer goes to the address the app had. When the phone has
// lost it, that is an address of the network.
//
// A connection its app has closed has no owner for sock_diag and for skuid, so
// it is not closed with its route. Nothing of it leaves without an entry.
func kept(rs Ruleset, caps Caps) []chain {
	if rs.empty() {
		return nil
	}
	out := []chain{
		{name: "echo", kind: hFlt, hook: "prerouting", priority: echoPrio, rules: []rule{{{op: opIifLo}, {op: opForeign}, {op: opSetEcho}}}},
		{name: "closed", kind: hFlt, hook: "output", priority: closedPrio, rules: []rule{
			{{op: opOifLo}, {op: opAccept}},
			{{op: opLocal}, {op: opAccept}},
			{{op: opEcho}, {op: opDrop}},
			{{op: opFromLoop4}, {op: opDrop}},
			{{op: opFromLoop6}, {op: opDrop}},
			{{op: opForeign}, {op: opReply}, {op: opAnyRoute}, {op: opDrop}},
			{{op: opL4proto, n: tcp}, {op: opStrayReset}, {op: opAnyApp}, {op: opDrop}},
		}},
	}
	if caps.owners() {
		out[1].rules = append(out[1].rules, rule{{op: opOwned}, {op: opAccept}},
			rule{{op: opL4proto, n: tcp}, {op: opResumed}, {op: opBPF, s: progApps}, {op: opDrop}})
	}
	if rs.redirects() {
		out = append(out, chain{name: "out", kind: hNat, hook: "output", priority: -100, rules: []rule{{{op: opAccept}}, {{op: opRedirect, n: 9}}}})
	}
	return out
}

// A lookup redirected to a listener is tracked in a conntrack zone numbered as
// the listener's port, so a source port used before by another owner brings no
// other path along. The listener's answers, and the kernel's word that nobody
// listens, belong to the same zone.
func lookupZone(match stmt, port int) rule {
	return rule{{op: opL4proto, n: udp}, {op: opDport, n: 53}, match, {op: opSetZone, n: uint32(port)}}
}

func answersZone(port int, fams ...uint32) []rule {
	n := uint32(port)
	out := []rule{{{op: opOifLo}, {op: opL4proto, n: udp}, {op: opSport, n: n}, {op: opSetZone, n: n}, {op: opAccept}}}
	for _, fam := range fams {
		proto, about := uint32(icmp), opAbout4
		if fam == v6 {
			proto, about = icm6, opAbout6
		}
		out = append(out, rule{{op: opOifLo}, {op: opNfproto, n: fam}, {op: opL4proto, n: proto}, {op: about, n: n}, {op: opSetZone, n: n}, {op: opAccept}})
	}
	return out
}

// Linux opens a TCP connection on the entry of an earlier one with the same
// addresses and ports when that one was never answered or was cut in a way
// conntrack does not take for its end, and the entry's listener comes with it.
// So a connection may only begin at a listener of its owner.
func ledTo(port int, then ...stmt) rule {
	return append(rule{{op: opL4proto, n: tcp}, {op: opSYN}, {op: opLed}, {op: opDport, n: uint32(port)}}, then...)
}

// reports refuses the kernel's word to the network of which groups have been
// joined: it has no owner, and names the group an app on a route has joined.
// The phone itself needs mDNS and the groups in which its neighbours look for
// its IPv6 addresses. Each group is in a report of its own (answerSettings).
func reports() []rule {
	mld := rule{{op: opL4proto, n: icm6}, {op: opMLD1}}
	return []rule{
		{{op: opL4proto, n: igmp}, {op: opGroup4Not}, {op: opDrop}},
		{{op: opL4proto, n: icm6}, {op: opMLD2}, {op: opDrop}},
		append(slices.Clone(mld), stmt{op: opGroup6}, stmt{op: opAccept}),
		append(slices.Clone(mld), stmt{op: opNeighbours}, stmt{op: opAccept}),
		append(slices.Clone(mld), stmt{op: opDrop}),
	}
}

func ledChain(c Choice) string {
	if c.Mitm {
		return mitmChain(c.Route, "led")
	}
	return routeChain(c.Route, "led")
}

func ledChains(s State, caps Caps) []chain {
	var out []chain
	add := func(c Choice, ports ...int) {
		ch := chain{name: ledChain(c), kind: hFlt}
		for _, p := range ports {
			ch.rules = append(ch.rules, rule{{op: opDport, n: uint32(p)}, {op: opAccept}})
		}
		ch.rules = append(ch.rules, rule{{op: opRejectTCP}})
		out = append(out, ch)
	}
	if s.Mitm != nil {
		add(Choice{Route: direct, Mitm: true}, s.Mitm.TCP)
	}
	for _, r := range s.Routes {
		ports := []int{r.TCP}
		if caps.udpMode(r) == udpDNS {
			ports = append(ports, r.DNS)
		}
		add(Choice{Route: r.ID}, ports...)
		if s.Mitm != nil {
			add(Choice{Route: r.ID, Mitm: true}, append(ports, s.Mitm.TCP)...)
		}
	}
	return out
}

func compile(s State, caps Caps) Ruleset {
	rs := steer(s, caps)
	rs.Kept = kept(rs, caps)
	if len(rs.Kept) > 0 && caps.owners() {
		rs.Progs = append(rs.Progs, Prog{Name: progApps, Rest: true, Unlisted: true})
	}
	return rs
}

func steer(s State, caps Caps) Ruleset {
	rs := Ruleset{IPv6: caps.IPv6}
	steered := State{Routes: s.Routes, Mitm: s.Mitm, UIDs: map[uint32]Choice{}}
	def := Default{Choice: Choice{Route: direct}}
	if s.Default != nil {
		def = *s.Default
	}
	rest := def.Reject || def.Route != direct || def.Mitm
	resolver := s.DNS != nil && s.DNS.Resolver
	var dnsUIDs []uint32
	if resolver {
		dnsUIDs = append(dnsUIDs, aidDNS)
	}
	routeUIDs := map[string][]uint32{}
	held := s.held()
	var noDNS []uint32
	for _, uid := range s.sortedUIDs() {
		c := s.UIDs[uid]
		if c.DNS {
			dnsUIDs = append(dnsUIDs, uid)
		} else if def.DNS {
			noDNS = append(noDNS, uid)
		}
		if c.Route != direct && !slices.Contains(held, uid) {
			routeUIDs[c.Route] = append(routeUIDs[c.Route], uid)
		}
		if c.Route != direct || c.Mitm || rest {
			steered.UIDs[uid] = c
		}
	}
	if len(dnsUIDs) > 0 || def.DNS {
		rs.DNS = &DNSRules{V4: dnsChains(s.DNS.Port, caps, false), V6: dnsChains(s.DNS.Port, caps, true)}
		rs.Progs = append(rs.Progs, Prog{Name: progDNS, UIDs: dnsUIDs, Except: noDNS, Rest: def.DNS, Unlisted: def.DNS, Tagged: resolver})
	}
	for _, uid := range held {
		steered.UIDs[uid] = Choice{Route: direct}
	}
	if len(steered.UIDs) == 0 && !rest {
		if rs.DNS != nil && caps.Led && caps.Redirect {
			led := chain{name: "led", kind: hFlt, hook: "output", priority: ledPrio, rules: []rule{
				ledTo(s.DNS.Port, stmt{op: opBPF, s: progDNS}, stmt{op: opAccept}),
				ledTo(s.DNS.Port, stmt{op: opRejectTCP}),
			}}
			rs.DNS.V4 = append(rs.DNS.V4, led)
			if caps.IPv6 {
				rs.DNS.V6 = append(rs.DNS.V6, led)
			}
		}
		return rs
	}
	routed := s.routed()
	others := Prog{Name: progOthers, Others: routed || def.Reject}
	if s.Default != nil {
		others.Unlisted, others.Except = true, s.sortedUIDs()
	}
	listedOff := func(route string) []uint32 {
		var out []uint32
		for _, uid := range s.sortedUIDs() {
			if s.UIDs[uid].Route != route && !slices.Contains(held, uid) {
				out = append(out, uid)
			}
		}
		return append(out, held...)
	}
	dns := s.DNS
	s = steered
	natOut := chain{name: "nat_out", kind: hNat, hook: "output", priority: -100, rules: []rule{{{op: opOifLo}, {op: opAccept}}}}
	mangleOut := chain{name: "mangle_out", kind: hMgl, hook: "output", priority: -150, rules: []rule{{{op: opOifLo}, {op: opAccept}}}}
	closed := chain{name: "closed_out", kind: hFlt, hook: "output", priority: closedPrio, rules: []rule{
		{{op: opOifLo}, {op: opAccept}},
		{{op: opMarkBit}, {op: opAccept}},
		{{op: opLocal}, {op: opAccept}},
	}}
	if routed || def.Reject {
		closed.rules = slices.Insert(closed.rules, 1, reports()...)
	}
	zone := chain{name: "zone_out", kind: hFlt, hook: "output", priority: zonePrio}
	led := chain{name: "led_out", kind: hFlt, hook: "output", priority: ledPrio, rules: []rule{{{op: opNfproto, n: v4}, {op: opNotHome}, {op: opAccept}}}}
	if rs.DNS != nil {
		led.rules = append(led.rules, ledTo(dns.Port, stmt{op: opBPF, s: progDNS}, stmt{op: opAccept}))
	}
	var lookups []rule
	zoned := map[int]bool{}
	for _, r := range s.Routes {
		uids := routeUIDs[r.ID]
		if len(uids) == 0 && def.Route != r.ID || !caps.owners() {
			continue
		}
		name := routeProg(r.ID)
		prog := Prog{Name: name, UIDs: uids}
		if def.Route == r.ID {
			prog.Rest, prog.Except = true, listedOff(r.ID)
		}
		rs.Progs = append(rs.Progs, prog)
		match := stmt{op: opBPF, s: name}
		natOut.rules = append(natOut.rules, rule{{op: opL4proto, n: tcp}, {op: opDport, n: 53}, match, {op: opJump, s: routeChain(r.ID, "tcp")}})
		at := r.TCP
		if caps.udpMode(r) == udpDNS {
			at = r.DNS
		}
		led.rules = append(led.rules, ledTo(at, match, stmt{op: opAccept}))
		if caps.udpMode(r) == udpDNS {
			natOut.rules = append(natOut.rules, rule{{op: opL4proto, n: udp}, {op: opDport, n: 53}, match, {op: opJump, s: routeChain(r.ID, "dns")}})
			if caps.Zones && caps.Redirect {
				if !zoned[r.DNS] {
					zoned[r.DNS] = true
					fams := []uint32{v4}
					if caps.IPv6 {
						fams = append(fams, v6)
					}
					zone.rules = append(zone.rules, answersZone(r.DNS, fams...)...)
				}
				lookups = append(lookups, lookupZone(match, r.DNS))
			}
		}
		closed.rules = append(closed.rules, rule{match, {op: opGoto, s: closedAll}})
		mangleOut.rules = append(mangleOut.rules, rule{{op: opL4proto, n: udp}, {op: opDport, n: 53}, match, {op: opJump, s: routeChain(r.ID, "udp")}})
	}
	if (routed || def.Reject) && caps.owners() {
		prog := others
		prog.Name, prog.Isolated, prog.UIDs = progLeak, true, append([]uint32{aidMedia}, held...)
		if !resolver {
			prog.UIDs = append(prog.UIDs, aidDNS)
		}
		if def.Reject {
			prog.Rest = true
		}
		rs.Progs = append(rs.Progs, prog)
		leak := stmt{op: opBPF, s: progLeak}
		for _, p := range []uint32{53, dotPort} {
			mangleOut.rules = append(mangleOut.rules,
				rule{{op: opL4proto, n: tcp}, {op: opDport, n: p}, leak, {op: opRejectTCP}},
				rule{{op: opL4proto, n: udp}, {op: opDport, n: p}, leak, {op: opReject}})
		}
	}
	natOut.rules = append(natOut.rules,
		rule{{op: opL4proto, n: tcp}, {op: opVmap, s: "tcp_policy"}},
		rule{{op: opL4proto, n: udp}, {op: opDport, n: 53}, {op: opVmap, s: "dns_policy"}})
	mangleOut.rules = append(mangleOut.rules, rule{{op: opL4proto, n: udp}, {op: opVmap, s: "udp_policy"}})
	tcpOf := func(c Choice) string {
		switch {
		case c.Mitm:
			return mitmChain(c.Route, "tcp")
		case c.Route != direct:
			return routeChain(c.Route, "tcp")
		}
		return ""
	}
	udpOf := func(c Choice) string {
		switch {
		case c.Mitm:
			return mitmChain(c.Route, "udp")
		case c.Route != direct:
			return routeChain(c.Route, "udp")
		}
		return ""
	}
	dnsOf := func(c Choice) string {
		if r, ok := s.route(c.Route); ok && caps.udpMode(r) == udpDNS {
			return routeChain(r.ID, "dns")
		}
		return ""
	}
	closedOf := func(c Choice) string {
		switch {
		case c.Route != direct:
			return closedAll
		case c.Mitm:
			return closedMitm
		}
		return ""
	}
	if rest && !def.Reject {
		natOut.rules = append(natOut.rules, rule{{op: opL4proto, n: tcp}, {op: opApps}, {op: opGoto, s: tcpOf(def.Choice)}})
		if d := dnsOf(def.Choice); d != "" {
			natOut.rules = append(natOut.rules, rule{{op: opL4proto, n: udp}, {op: opDport, n: 53}, {op: opApps}, {op: opGoto, s: d}})
		}
		mangleOut.rules = append(mangleOut.rules, rule{{op: opL4proto, n: udp}, {op: opApps}, {op: opGoto, s: udpOf(def.Choice)}})
	}
	closed.rules = append(closed.rules, rule{{op: opVmap, s: "closed_policy"}})
	if def.Reject {
		closed.rules = append(closed.rules, rule{{op: opApps}, {op: opGoto, s: closedAll}})
	} else if rest {
		closed.rules = append(closed.rules, rule{{op: opApps}, {op: opGoto, s: closedOf(def.Choice)}})
	}
	if routed || def.Reject {
		closed.rules = append(closed.rules, rule{{op: opIsolated}, {op: opGoto, s: closedAll}}, rule{{op: opSkuid, n: aidMedia}, {op: opGoto, s: closedAll}})
	}
	if (routed || def.Reject || def.Mitm) && caps.owners() {
		others.Rest, others.UIDs = def.Reject, held
		rs.Progs = append(rs.Progs, others)
		closed.rules = append(closed.rules, rule{{op: opBPF, s: progOthers}, {op: opGoto, s: closedAll}})
	}
	starts := rule{{op: opL4proto, n: tcp}, {op: opSYN}, {op: opLed}}
	led.rules = append(led.rules, append(slices.Clone(starts), stmt{op: opVmap, s: "led_policy"}))
	if rest && !def.Reject {
		led.rules = append(led.rules, append(slices.Clone(starts), stmt{op: opApps}, stmt{op: opGoto, s: ledChain(def.Choice)}))
	}
	led.rules = append(led.rules, append(slices.Clone(starts), stmt{op: opRejectTCP}))
	pre := chain{name: "pre", kind: hFlt, hook: "prerouting", priority: -150}
	var routes []chain
	for i, r := range s.Routes {
		mark := uint32(cmp.Or(r.number, i+1)) * ctMarkStep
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
	routes = append(routes, chain{name: closedAll, kind: hFlt, rules: []rule{{{op: opL4proto, n: tcp}, {op: opRejectTCP}}, {{op: opReject}}}})
	if m := s.Mitm; m != nil {
		c := chain{name: closedMitm, kind: hFlt}
		for _, p := range m.Ports {
			c.rules = append(c.rules, rule{{op: opL4proto, n: tcp}, {op: opDport, n: uint32(p)}, {op: opRejectTCP}})
		}
		routes = append(routes, c)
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
	closedMap := vmap{name: "closed_policy"}
	ledMap := vmap{name: "led_policy"}
	for _, uid := range s.sortedUIDs() {
		c := s.UIDs[uid]
		tcpMap.elements = append(tcpMap.elements, element{uid, tcpOf(c)})
		udpMap.elements = append(udpMap.elements, element{uid, udpOf(c)})
		refuse := closedOf(c)
		if slices.Contains(held, uid) {
			refuse = closedAll
		}
		closedMap.elements = append(closedMap.elements, element{uid, refuse})
		at := closedAll
		if c.Route != direct || c.Mitm {
			at = ledChain(c)
		}
		ledMap.elements = append(ledMap.elements, element{uid, at})
		if d := dnsOf(c); d != "" || rest {
			dnsMap.elements = append(dnsMap.elements, element{uid, d})
		}
	}
	rs.Maps = []vmap{tcpMap, udpMap, dnsMap, closedMap}
	if len(lookups) > 0 {
		zone.rules = append(append(zone.rules, rule{{op: opOifLo}, {op: opAccept}}), lookups...)
		rs.Chains = append(rs.Chains, zone)
	}
	rs.Chains = append(rs.Chains, natOut, mangleOut)
	if caps.Led && caps.Redirect {
		rs.Maps = append(rs.Maps, ledMap)
		rs.Chains = append(rs.Chains, led)
		routes = append(routes, ledChains(s, caps)...)
	}
	rs.Chains = append(rs.Chains, closed)
	if rs.Policy {
		in := chain{name: "in", kind: hFlt, hook: "input", priority: 0, rules: []rule{
			{{op: opIifLo}, {op: opMarkBit}, {op: opOwned}, {op: opAccept}},
			{{op: opIifLo}, {op: opMarkBit}, {op: opReject}},
		}}
		post := chain{name: "post", kind: hFlt, hook: "postrouting", priority: 0, rules: []rule{
			{{op: opMarkBit}, {op: opOifNotLo}, {op: opDrop}},
		}}
		rs.Chains = append(rs.Chains, pre, in, post)
	}
	rs.Chains = append(rs.Chains, routes...)
	return rs
}

var (
	mdns4      = []byte{224, 0, 0, 251}
	mdns6      = []byte{0xff, 0x02, 15: 0xfb}
	neighbours = []byte{0xff, 0x02, 11: 1, 12: 0xff}
)

const (
	mldReport1 = 131
	mldDone    = 132
	mldReport2 = 143
)

// Where an ICMP error names the port its packet was sent to.
const (
	about4 = 8 + 20 + 2
	about6 = 8 + 40 + 2
)

func (s stmt) String() string {
	switch s.op {
	case opNfproto:
		if s.n == v6 {
			return "meta nfproto ipv6"
		}
		return "meta nfproto ipv4"
	case opL4proto:
		return "meta l4proto " + map[uint32]string{tcp: "tcp", udp: "udp", icmp: "icmp", icm6: "ipv6-icmp", igmp: "igmp"}[s.n]
	case opDport:
		return fmt.Sprintf("th dport %d", s.n)
	case opSport:
		return fmt.Sprintf("th sport %d", s.n)
	case opAbout4:
		return fmt.Sprintf("@th,%d,16 %d", 8*about4, s.n)
	case opAbout6:
		return fmt.Sprintf("@th,%d,16 %d", 8*about6, s.n)
	case opSetZone:
		return fmt.Sprintf("ct zone set %d", s.n)
	case opSYN:
		return "tcp flags & (fin | syn | rst | ack) == syn"
	case opLed:
		return "ct status dnat"
	case opNotHome:
		return "ip daddr != 127.0.0.1"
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
	case opBPF:
		return `xt match "bpf" @` + s.s
	case opRejectPort:
		if s.n == v6 {
			return "reject with icmpv6 port-unreachable"
		}
		return "reject with icmp port-unreachable"
	case opApps:
		return fmt.Sprintf("meta skuid %d-%d", firstAppUID, lastAppUID)
	case opIsolated:
		return fmt.Sprintf("meta skuid %d-%d", firstIsolatedUID, lastIsolatedUID)
	case opLocal:
		return "fib daddr type local"
	case opOwned:
		return "meta skuid >= 0"
	case opForeign:
		return "fib saddr type != local"
	case opSetEcho:
		return fmt.Sprintf("meta mark set meta mark | 0x%08x", echoBit)
	case opStrayReset:
		return "tcp flags & rst == rst ct state invalid"
	case opResumed:
		return "tcp flags & (syn | rst) == 0x0 ct state invalid,new"
	case opAnyApp:
		return fmt.Sprintf("meta skuid >= %d", firstAppUID)
	case opEcho:
		return fmt.Sprintf("meta mark & 0x%08x == 0x%08x", echoBit, echoBit)
	case opGoto:
		return "goto " + s.s
	case opFromLoop4:
		return "ip saddr 127.0.0.0/8"
	case opFromLoop6:
		return "ip6 saddr ::1"
	case opReply:
		return "ct direction reply"
	case opAnyRoute:
		return fmt.Sprintf("ct mark & 0x%08x != 0", ctMarkMask)
	case opGroup4Not:
		return fmt.Sprintf("@th,32,32 != 0x%x", mdns4)
	case opGroup6:
		return fmt.Sprintf("@th,64,128 0x%x", mdns6)
	case opNeighbours:
		return fmt.Sprintf("@th,64,104 0x%x", neighbours)
	case opMLD2:
		return fmt.Sprintf("icmpv6 type %d", mldReport2)
	case opMLD1:
		return fmt.Sprintf("icmpv6 type %d-%d", mldReport1, mldDone)
	}
	return "?"
}

func writeRules(b *strings.Builder, rules []rule) {
	for _, rl := range rules {
		parts := make([]string, len(rl))
		for i, s := range rl {
			parts[i] = s.String()
		}
		fmt.Fprintf(b, "\t\t%s\n", strings.Join(parts, " "))
	}
}

func writeChains(b *strings.Builder, chains []chain) {
	for _, c := range chains {
		fmt.Fprintf(b, "\tchain %s {\n", c.name)
		if c.hook != "" {
			fmt.Fprintf(b, "\t\ttype %s hook %s priority %d; policy accept;\n", c.kind, c.hook, c.priority)
		}
		writeRules(b, c.rules)
		b.WriteString("\t}\n")
	}
}

func nums(us []uint32) []string {
	out := make([]string, len(us))
	for i, u := range us {
		out[i] = fmt.Sprint(u)
	}
	return out
}

func (r Ruleset) Text() string {
	var b strings.Builder
	for _, p := range r.Progs {
		uids := nums(p.UIDs)
		how := "the socket's owner"
		if p.Tagged {
			how = "the socket's owner, or for owners below 10000 its traffic tag uid,"
		}
		if p.Rest {
			uids = append(uids, fmt.Sprintf("%d-%d except { %s }", firstAppUID, lastAppUID, strings.Join(nums(p.Except), ", ")))
		}
		if p.Isolated {
			uids = append(uids, fmt.Sprintf("%d-%d", firstIsolatedUID, lastIsolatedUID))
		}
		if p.Others {
			uids = append(uids, fmt.Sprintf("isolated uids of users 1 to %d", guardedUsers-1), fmt.Sprintf("%d and up", guardedUsers*perUserRange))
		}
		if p.Unlisted {
			uids = append(uids, fmt.Sprintf("app uids of users 1 to %d except { %s }", guardedUsers-1, strings.Join(nums(p.Except), ", ")))
		}
		fmt.Fprintf(&b, "# bpf @%s: %s is one of { %s }\n", p.Name, how, strings.Join(uids, ", "))
	}
	if d := r.DNS; d != nil {
		for _, t := range []struct {
			fam    string
			chains []chain
		}{{"ip", d.V4}, {"ip6", d.V6}} {
			fmt.Fprintf(&b, "table %s %s {\n", t.fam, dnsTable)
			writeChains(&b, t.chains)
			b.WriteString("}\n")
		}
	}
	if len(r.Kept) > 0 {
		fmt.Fprintf(&b, "table inet %s {\n", keptTable)
		writeChains(&b, r.Kept)
		b.WriteString("}\n")
	}
	if !r.routed() {
		return b.String()
	}
	fmt.Fprintf(&b, "table inet %s {\n", tableName)
	for _, m := range r.Maps {
		fmt.Fprintf(&b, "\tmap %s {\n\t\ttype uid : verdict\n", m.name)
		if len(m.elements) > 0 {
			b.WriteString("\t\telements = {")
			for i, e := range m.elements {
				if i > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "\n\t\t\t%d : %s", e.uid, e.verdict())
			}
			b.WriteString("\n\t\t}\n")
		}
		b.WriteString("\t}\n")
	}
	writeChains(&b, r.Chains)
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
