package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const (
	guardTableName = "popcan_guard"
	guardTurnName  = "popcan_guard2"
	guardPriority  = -250
	adbPort        = 5555
	maxGuardPorts  = 64
	maxGuardIfaces = 16
	maxGuardNets   = 64
	maxGuardDNS    = 8
	maxGuardSize   = 64 << 10
	perUserRange   = 100000
	guardedUsers   = 1000
)

var alwaysGuarded = []netip.Prefix{netip.MustParsePrefix("169.254.0.0/16")}

// GuardConfig is what the system app sets: listener ports beyond the fixed
// ones, such as a sidecar's API port.
type GuardConfig struct {
	Ports   []int    `json:"ports"`
	Subnets []string `json:"subnets,omitempty"`
}

// Container is the network the container runtime gave Android, recorded by
// popcan-init before Android adds interfaces of its own.
type Container struct {
	Interfaces []Iface  `json:"interfaces"`
	DNS        []string `json:"dns,omitempty"`
}

type Iface struct {
	Name     string   `json:"name"`
	Prefixes []string `json:"prefixes,omitempty"`
}

// Guard is what app uids may not reach: local listener ports, the
// container's own interfaces and their subnets.
type Guard struct {
	Ports      []int
	Interfaces []string
	Nets4      []netip.Prefix
	Nets6      []netip.Prefix
	DNS4       []netip.Addr
	DNS6       []netip.Addr
}

type guardStatus struct {
	Applied    bool     `json:"applied"`
	Error      string   `json:"error,omitempty"`
	Ports      []int    `json:"ports"`
	ExtraPorts []int    `json:"extraPorts"`
	ExtraNets  []string `json:"extraSubnets"`
	Interfaces []string `json:"interfaces"`
	Subnets    []string `json:"subnets"`
	DNS        []string `json:"dns"`
	Binds      bool     `json:"binds"`
}

func decodeGuardConfig(b []byte) (GuardConfig, error) {
	var c GuardConfig
	if len(b) > maxGuardSize {
		return c, badState("guard config larger than %d bytes", maxGuardSize)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return GuardConfig{}, badState("not a guard config object")
	}
	return c.normalize()
}

func (c GuardConfig) normalize() (GuardConfig, error) {
	if len(c.Ports) > maxGuardPorts {
		return GuardConfig{}, badState("more than %d ports", maxGuardPorts)
	}
	for _, p := range c.Ports {
		if !validPort(p, false) {
			return GuardConfig{}, badState("ports must be 1 to 65535")
		}
	}
	c.Ports = slices.Clone(c.Ports)
	if c.Ports == nil {
		c.Ports = []int{}
	}
	slices.Sort(c.Ports)
	c.Ports = slices.Compact(c.Ports)
	if len(c.Subnets) > maxGuardNets/2 {
		return GuardConfig{}, badState("more than %d subnets", maxGuardNets/2)
	}
	var nets []netip.Prefix
	for _, n := range c.Subnets {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return GuardConfig{}, badState("subnet %q", n)
		}
		p = p.Masked()
		if p.Bits() < 8 && p.Addr().Is4() || p.Bits() < 16 && p.Addr().Is6() || p.Addr().IsLoopback() {
			return GuardConfig{}, badState("subnet %q is too wide or loopback", n)
		}
		nets = append(nets, p)
	}
	slices.SortFunc(nets, netip.Prefix.Compare)
	nets = slices.Compact(nets)
	c.Subnets = strs(nets)
	if len(c.Subnets) == 0 {
		c.Subnets = nil
	}
	return c, nil
}

func validIfname(n string) bool {
	if n == "" || len(n) > 15 || n == "lo" {
		return false
	}
	for _, r := range n {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

func decodeContainer(b []byte) (Container, error) {
	var c Container
	if len(b) > maxGuardSize {
		return c, badState("container record larger than %d bytes", maxGuardSize)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return Container{}, badState("not a container record")
	}
	if _, err := buildGuard(c, GuardConfig{}, nil); err != nil {
		return Container{}, err
	}
	return c, nil
}

func parseResolvConf(b []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() && len(out) < maxGuardDNS {
		f := strings.Fields(sc.Text())
		if len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		if a, err := netip.ParseAddr(f[1]); err == nil && !a.IsLoopback() {
			out = append(out, a.Unmap().String())
		}
	}
	return out
}

func listenerPorts(s State) []int {
	var out []int
	for _, r := range s.Routes {
		for _, p := range []int{r.TCP, r.UDP, r.DNS} {
			if p != 0 {
				out = append(out, p)
			}
		}
	}
	if s.Mitm != nil {
		out = append(out, s.Mitm.TCP)
	}
	if s.DNS != nil {
		out = append(out, s.DNS.Port)
	}
	return out
}

func buildGuard(c Container, cfg GuardConfig, listeners []int) (Guard, error) {
	var g Guard
	if len(c.Interfaces) > maxGuardIfaces {
		return g, badState("more than %d interfaces", maxGuardIfaces)
	}
	if len(c.DNS) > maxGuardDNS {
		return g, badState("more than %d resolvers", maxGuardDNS)
	}
	ports := append([]int{adbPort}, cfg.Ports...)
	ports = append(ports, listeners...)
	slices.Sort(ports)
	g.Ports = slices.Compact(ports)
	for _, i := range c.Interfaces {
		if !validIfname(i.Name) {
			return Guard{}, badState("interface %q", i.Name)
		}
		if slices.Contains(g.Interfaces, i.Name) {
			continue
		}
		g.Interfaces = append(g.Interfaces, i.Name)
		for _, s := range i.Prefixes {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return Guard{}, badState("prefix %q", s)
			}
			p = p.Masked()
			a := p.Addr()
			if a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || p.Bits() == 0 {
				continue
			}
			if a.Is4() {
				g.Nets4 = append(g.Nets4, p)
			} else {
				g.Nets6 = append(g.Nets6, p)
			}
		}
	}
	extra := slices.Clone(alwaysGuarded)
	for _, n := range cfg.Subnets {
		p, err := netip.ParsePrefix(n)
		if err != nil {
			return Guard{}, badState("subnet %q", n)
		}
		extra = append(extra, p.Masked())
	}
	for _, p := range extra {
		if p.Addr().Is4() {
			g.Nets4 = append(g.Nets4, p)
		} else {
			g.Nets6 = append(g.Nets6, p)
		}
	}
	if len(g.Nets4)+len(g.Nets6) > maxGuardNets+len(extra) {
		return Guard{}, badState("more than %d subnets", maxGuardNets)
	}
	g.Nets4 = mergePrefixes(g.Nets4)
	g.Nets6 = mergePrefixes(g.Nets6)
	for _, s := range c.DNS {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return Guard{}, badState("resolver %q", s)
		}
		a = a.Unmap()
		if !inAny(a, g.Nets4) && !inAny(a, g.Nets6) {
			continue
		}
		if a.Is4() && !slices.Contains(g.DNS4, a) {
			g.DNS4 = append(g.DNS4, a)
		} else if a.Is6() && !slices.Contains(g.DNS6, a) {
			g.DNS6 = append(g.DNS6, a)
		}
	}
	return g, nil
}

func inAny(a netip.Addr, ps []netip.Prefix) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func mergePrefixes(ps []netip.Prefix) []netip.Prefix {
	slices.SortFunc(ps, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	var out []netip.Prefix
	for _, p := range ps {
		if len(out) > 0 && out[len(out)-1].Overlaps(p) {
			if p.Bits() < out[len(out)-1].Bits() {
				out[len(out)-1] = p
			}
			continue
		}
		out = append(out, p)
	}
	return out
}

// appUIDRanges lists, for users 0 to guardedUsers-1, the uids of apps and
// their SDK sandboxes (app ids 10000 to 29999) and of isolated processes
// (app ids 90000 to 99999), then every uid of any later user.
func appUIDRanges() [][2]uint32 {
	var out [][2]uint32
	for u := uint32(0); u < guardedUsers; u++ {
		base := u * perUserRange
		out = append(out, [2]uint32{base + firstAppUID, base + lastAppUID}, [2]uint32{base + 90000, base + 99999})
	}
	return append(out, [2]uint32{guardedUsers * perUserRange, 0xfffffffe})
}

func isAppUID(uid uint32) bool {
	for _, r := range appUIDRanges() {
		if uid >= r[0] && uid <= r[1] {
			return true
		}
	}
	return false
}

type gverdict int

const (
	gReject gverdict = iota
	gReturn
)

type grule struct {
	l4      byte
	local   bool
	dns     int
	oif     string
	nets    int
	verdict gverdict
}

func (g Guard) rules() []grule {
	var out []grule
	for _, l4 := range []byte{tcp, udp} {
		out = append(out, grule{l4: l4, local: true})
	}
	if len(g.DNS4) > 0 {
		out = append(out, grule{l4: tcp, dns: v4, verdict: gReturn}, grule{l4: udp, dns: v4, verdict: gReturn})
	}
	if len(g.DNS6) > 0 {
		out = append(out, grule{l4: tcp, dns: v6, verdict: gReturn}, grule{l4: udp, dns: v6, verdict: gReturn})
	}
	for _, n := range g.Interfaces {
		out = append(out, grule{l4: tcp, oif: n}, grule{oif: n})
	}
	if len(g.Nets4) > 0 {
		out = append(out, grule{l4: tcp, nets: v4}, grule{nets: v4})
	}
	if len(g.Nets6) > 0 {
		out = append(out, grule{l4: tcp, nets: v6}, grule{nets: v6})
	}
	return out
}

func (r grule) String() string {
	var parts []string
	switch {
	case r.dns == v4:
		parts = append(parts, "ip daddr @dns4")
	case r.dns == v6:
		parts = append(parts, "ip6 daddr @dns6")
	case r.oif != "":
		parts = append(parts, fmt.Sprintf("oifname %q", r.oif))
	case r.nets == v4:
		parts = append(parts, "ip daddr @nets4")
	case r.nets == v6:
		parts = append(parts, "ip6 daddr @nets6")
	}
	switch r.l4 {
	case tcp:
		parts = append(parts, "meta l4proto tcp")
	case udp:
		parts = append(parts, "meta l4proto udp")
	}
	if r.local {
		parts = append(parts, "th dport @ports", "fib daddr type local")
	}
	if r.dns != 0 {
		parts = append(parts, "th dport 53")
	}
	switch {
	case r.verdict == gReturn:
		parts = append(parts, "return")
	case r.l4 == tcp:
		parts = append(parts, "reject with tcp reset")
	default:
		parts = append(parts, "reject")
	}
	return strings.Join(parts, " ")
}

func (g Guard) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "table inet %s {\n", guardTableName)
	b.WriteString("\tset apps {\n\t\ttype uid\n\t\tflags interval\n\t\telements = {")
	for i, r := range appUIDRanges() {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, " %d-%d", r[0], r[1])
	}
	b.WriteString(" }\n\t}\n")
	ports := make([]string, len(g.Ports))
	for i, p := range g.Ports {
		ports[i] = fmt.Sprint(p)
	}
	fmt.Fprintf(&b, "\tset ports {\n\t\ttype inet_service\n\t\telements = { %s }\n\t}\n", strings.Join(ports, ", "))
	writeSet := func(name, typ string, interval bool, els []string) {
		if len(els) == 0 {
			return
		}
		fmt.Fprintf(&b, "\tset %s {\n\t\ttype %s\n", name, typ)
		if interval {
			b.WriteString("\t\tflags interval\n")
		}
		fmt.Fprintf(&b, "\t\telements = { %s }\n\t}\n", strings.Join(els, ", "))
	}
	writeSet("nets4", "ipv4_addr", true, strs(g.Nets4))
	writeSet("nets6", "ipv6_addr", true, strs(g.Nets6))
	writeSet("dns4", "ipv4_addr", false, strs(g.DNS4))
	writeSet("dns6", "ipv6_addr", false, strs(g.DNS6))
	fmt.Fprintf(&b, "\tchain out {\n\t\ttype filter hook output priority %d; policy accept;\n\t\tmeta skuid @apps jump app\n\t\tmeta skuid %d jump app\n\t\tmeta skuid %d meta l4proto udp jump app\n\t}\n", guardPriority, aidMedia, aidSystem)
	b.WriteString("\tchain app {\n")
	for _, r := range g.rules() {
		fmt.Fprintf(&b, "\t\t%s\n", r)
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

func strs[T fmt.Stringer](xs []T) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = x.String()
	}
	return out
}

func (g Guard) status(cfg GuardConfig, err error) guardStatus {
	st := guardStatus{Applied: err == nil, Ports: g.Ports, ExtraPorts: cfg.Ports, ExtraNets: cfg.Subnets, Interfaces: g.Interfaces,
		Subnets: append(strs(g.Nets4), strs(g.Nets6)...), DNS: append(strs(g.DNS4), strs(g.DNS6)...)}
	if err != nil {
		st.Error = err.Error()
	}
	if st.Ports == nil {
		st.Ports = []int{}
	}
	if st.ExtraPorts == nil {
		st.ExtraPorts = []int{}
	}
	if st.ExtraNets == nil {
		st.ExtraNets = []string{}
	}
	if st.Interfaces == nil {
		st.Interfaces = []string{}
	}
	return st
}
