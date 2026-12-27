//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

type linuxGuard struct{}

func (linuxGuard) applyGuard(g Guard) error { return applyGuardTable(g) }

func (linuxGuard) evict(ports []int) error {
	mptcp, reserve := noMPTCP(), reservePorts(ports)
	_, err := linuxKernel{}.destroy(squatting(ports))
	return errors.Join(mptcp, reserve, err)
}

func (linuxGuard) guardPresent() (bool, error) {
	c, err := netfilter()
	if err != nil {
		return false, err
	}
	tables, err := c.ListTablesOfFamily(nftables.TableFamilyINet)
	return slices.ContainsFunc(tables, func(t *nftables.Table) bool { return t.Name == guardTableName }), err
}

const (
	fromRulePref = 9502
	toRulePref   = 9503
)

func (linuxGuard) interfaces() ([]Iface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Iface
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		rec := Iface{Name: i.Name}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if p, err := netip.ParsePrefix(n.String()); err == nil {
					rec.Prefixes = append(rec.Prefixes, p.String())
				}
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func (linuxGuard) routeMain(from, to []netip.Prefix) error {
	var errs []error
	for _, fam := range []int{unix.AF_INET, unix.AF_INET6} {
		for _, r := range []struct {
			pref int
			want []netip.Prefix
			src  bool
		}{{fromRulePref, from, true}, {toRulePref, to, false}} {
			f := netlink.NewRule()
			f.Priority = r.pref
			have, err := netlink.RuleListFiltered(fam, f, netlink.RT_FILTER_PRIORITY)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			var seen []netip.Prefix
			for i := range have {
				n := have[i].Dst
				if r.src {
					n = have[i].Src
				}
				p, ok := ipnetPrefix(n)
				if ok && have[i].Table == unix.RT_TABLE_MAIN && slices.Contains(r.want, p) && !slices.Contains(seen, p) {
					seen = append(seen, p)
					continue
				}
				if err := netlink.RuleDel(&have[i]); err != nil {
					errs = append(errs, err)
				}
			}
			for _, p := range r.want {
				if p.Addr().Is4() != (fam == unix.AF_INET) || slices.Contains(seen, p) {
					continue
				}
				n := &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())}
				rule := netlink.NewRule()
				rule.Family, rule.Priority, rule.Table = fam, r.pref, unix.RT_TABLE_MAIN
				if r.src {
					rule.Src = n
				} else {
					rule.Dst = n
				}
				if err := netlink.RuleAdd(rule); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	return errors.Join(errs...)
}

func ipnetPrefix(n *net.IPNet) (netip.Prefix, bool) {
	if n == nil {
		return netip.Prefix{}, false
	}
	a, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return netip.Prefix{}, false
	}
	bits, _ := n.Mask.Size()
	return netip.PrefixFrom(a.Unmap(), bits), true
}

func snapshotContainer(resolvConf string) (Container, error) {
	var c Container
	ifs, err := net.Interfaces()
	if err != nil {
		return c, err
	}
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		rec := Iface{Name: i.Name}
		addrs, err := i.Addrs()
		if err != nil {
			return c, err
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if p, err := netip.ParsePrefix(n.String()); err == nil {
					rec.Prefixes = append(rec.Prefixes, p.Masked().String())
				}
			}
		}
		c.Interfaces = append(c.Interfaces, rec)
	}
	if b, err := os.ReadFile(resolvConf); err == nil {
		c.DNS = parseResolvConf(b)
	}
	return c, nil
}

func loadContainer(path, resolvConf string, logf func(string, ...any)) Container {
	if b, err := os.ReadFile(path); err == nil {
		if c, err := decodeContainer(b); err == nil {
			return c
		} else {
			logf("guard: ignoring %s: %v", path, err)
		}
	}
	c, err := snapshotContainer(resolvConf)
	if err != nil {
		logf("guard: interfaces: %v", err)
	}
	return c
}

// guardOnce runs before Android, from popcan-init: it records the network the
// container runtime gave Android and applies the guard, or fails the boot.
func guardOnce(containerPath, resolvConf, configPath, statePath string) error {
	c, err := snapshotContainer(resolvConf)
	if err != nil {
		return err
	}
	if len(c.Interfaces) > maxGuardIfaces {
		c.Interfaces = c.Interfaces[:maxGuardIfaces]
	}
	cfg, err := loadGuardConfig(configPath)
	if err != nil {
		cfg = GuardConfig{Ports: []int{}}
	}
	g, err := buildGuard(c, cfg, listenerPorts(loadState(statePath)))
	if err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(containerPath, b); err != nil {
		return err
	}
	if err := applyGuardTable(g); err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	return nil
}

func addrBytes(a netip.Addr) []byte { return a.AsSlice() }

func prefixBounds(p netip.Prefix) (start, next []byte, open bool) {
	start = p.Masked().Addr().AsSlice()
	last := append([]byte(nil), start...)
	host := len(last)*8 - p.Bits()
	for i := len(last) - 1; i >= 0 && host > 0; i-- {
		n := min(host, 8)
		last[i] |= byte(1<<n - 1)
		host -= n
	}
	next = append([]byte(nil), last...)
	for i := len(next) - 1; i >= 0; i-- {
		next[i]++
		if next[i] != 0 {
			return start, next, false
		}
	}
	return start, nil, true
}

func intervals(ranges [][2][]byte) []nftables.SetElement {
	var out []nftables.SetElement
	for _, r := range ranges {
		out = append(out, nftables.SetElement{Key: r[0]})
		if r[1] != nil {
			out = append(out, nftables.SetElement{Key: r[1], IntervalEnd: true})
		}
	}
	return out
}

func prefixElements(ps []netip.Prefix) []nftables.SetElement {
	var rs [][2][]byte
	for _, p := range ps {
		s, n, _ := prefixBounds(p)
		rs = append(rs, [2][]byte{s, n})
	}
	return intervals(rs)
}

func daddr(v int) *expr.Payload {
	if v == v6 {
		return &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 24, Len: 16}
	}
	return &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 16, Len: 4}
}

func nfproto(v int) []expr.Any {
	p := byte(unix.NFPROTO_IPV4)
	if v == v6 {
		p = unix.NFPROTO_IPV6
	}
	return []expr.Any{load(expr.MetaKeyNFPROTO), eq([]byte{p})}
}

func lookup(set *nftables.Set) *expr.Lookup {
	return &expr.Lookup{SourceRegister: 1, SetName: set.Name, SetID: set.ID}
}

func guardExprs(r grule, sets map[string]*nftables.Set) []expr.Any {
	var out []expr.Any
	switch {
	case r.dns != 0:
		name := "dns4"
		if r.dns == v6 {
			name = "dns6"
		}
		out = append(append(out, nfproto(r.dns)...), daddr(r.dns), lookup(sets[name]))
	case r.oif != "":
		out = append(out, load(expr.MetaKeyOIFNAME), eq(ifname(r.oif)))
	case r.nets != 0:
		name := "nets4"
		if r.nets == v6 {
			name = "nets6"
		}
		out = append(append(out, nfproto(r.nets)...), daddr(r.nets), lookup(sets[name]))
	}
	if r.l4 != 0 {
		out = append(out, load(expr.MetaKeyL4PROTO), eq([]byte{r.l4}))
	}
	if r.local {
		out = append(out, dport(), lookup(sets["ports"]),
			&expr.Fib{Register: 1, FlagDADDR: true, ResultADDRTYPE: true}, eq(binaryutil.NativeEndian.PutUint32(unix.RTN_LOCAL)))
	}
	if r.dns != 0 {
		out = append(out, dport(), eq(binaryutil.BigEndian.PutUint16(53)))
	}
	switch {
	case r.verdict == gReturn:
		out = append(out, &expr.Verdict{Kind: expr.VerdictReturn})
	case r.l4 == tcp:
		out = append(out, &expr.Reject{Type: unix.NFT_REJECT_TCP_RST})
	default:
		out = append(out, &expr.Reject{Type: unix.NFT_REJECT_ICMPX_UNREACH, Code: unix.NFT_REJECT_ICMPX_PORT_UNREACH})
	}
	return out
}

// A chain with a hook that is replaced by another lets a packet through that
// has passed the new one before it held rules and comes to the old one after it
// was unhooked. So the guard's chain stays and only its rules are exchanged. The
// kernel can also start rules a moment before the ranges of a set that came with
// them, and drop the ranges before the rules. So the new sets are there before
// the exchange, and the old ones go after it.
func applyGuardTable(g Guard) error {
	refusal := changeGuard(g)
	if refusal == nil {
		return nil
	}
	c, err := netfilter()
	if err != nil {
		return err
	}
	t := guardTable()
	c.AddTable(t)
	c.DelTable(t)
	c.AddTable(t)
	sets, err := guardSets(c, t, g, "")
	if err != nil {
		return err
	}
	guardRules(c, t, g, sets)
	if err := c.Flush(); err != nil {
		return err
	}
	log.Printf("guard replaced as a whole, a change in place failed: %v", refusal)
	return nil
}

func guardTable() *nftables.Table {
	return &nftables.Table{Name: guardTableName, Family: nftables.TableFamilyINet}
}

func changeGuard(g Guard) error {
	c, err := netfilter()
	if err != nil {
		return err
	}
	t := guardTable()
	c.AddTable(t)
	if err := c.Flush(); err != nil {
		return err
	}
	old, err := c.GetSets(t)
	if err != nil {
		return err
	}
	turn := 0
	for _, s := range old {
		if _, n, ok := strings.Cut(s.Name, "_"); ok {
			i, _ := strconv.Atoi(n)
			turn = max(turn, i)
		}
	}
	sets, err := guardSets(c, t, g, fmt.Sprintf("_%d", turn+1))
	if err != nil {
		return err
	}
	if err := c.Flush(); err != nil {
		return err
	}
	c.FlushTable(t)
	guardRules(c, t, g, sets)
	if err := c.Flush(); err != nil {
		return err
	}
	for _, s := range old {
		c.DelSet(s)
	}
	if err := c.Flush(); err != nil {
		log.Printf("the guard is in place, sets it no longer needs stay: %v", err)
	}
	return nil
}

func guardSets(c *nftables.Conn, t *nftables.Table, g Guard, turn string) (map[string]*nftables.Set, error) {
	sets := map[string]*nftables.Set{}
	add := func(s *nftables.Set, els []nftables.SetElement) error {
		name := s.Name
		s.Name += turn
		const chunk = 400
		first := els
		if len(first) > chunk {
			first = els[:chunk]
		}
		if err := c.AddSet(s, first); err != nil {
			return fmt.Errorf("set %s: %w", s.Name, err)
		}
		for i := chunk; i < len(els); i += chunk {
			if err := c.SetAddElements(s, els[i:min(i+chunk, len(els))]); err != nil {
				return fmt.Errorf("set %s: %w", s.Name, err)
			}
		}
		sets[name] = s
		return nil
	}
	var uids [][2][]byte
	for _, r := range appUIDRanges() {
		uids = append(uids, [2][]byte{binaryutil.BigEndian.PutUint32(r[0]), binaryutil.BigEndian.PutUint32(r[1] + 1)})
	}
	if err := add(&nftables.Set{Table: t, Name: "apps", KeyType: nftables.TypeUID, Interval: true, KeyByteOrder: binaryutil.BigEndian}, intervals(uids)); err != nil {
		return nil, err
	}
	var ports []nftables.SetElement
	for _, p := range g.Ports {
		ports = append(ports, nftables.SetElement{Key: binaryutil.BigEndian.PutUint16(uint16(p))})
	}
	if err := add(&nftables.Set{Table: t, Name: "ports", KeyType: nftables.TypeInetService}, ports); err != nil {
		return nil, err
	}
	if len(g.Nets4) > 0 {
		if err := add(&nftables.Set{Table: t, Name: "nets4", KeyType: nftables.TypeIPAddr, Interval: true}, prefixElements(g.Nets4)); err != nil {
			return nil, err
		}
	}
	if len(g.Nets6) > 0 {
		if err := add(&nftables.Set{Table: t, Name: "nets6", KeyType: nftables.TypeIP6Addr, Interval: true}, prefixElements(g.Nets6)); err != nil {
			return nil, err
		}
	}
	addrSet := func(name string, typ nftables.SetDatatype, as []netip.Addr) error {
		if len(as) == 0 {
			return nil
		}
		var els []nftables.SetElement
		for _, a := range as {
			els = append(els, nftables.SetElement{Key: addrBytes(a)})
		}
		return add(&nftables.Set{Table: t, Name: name, KeyType: typ}, els)
	}
	if err := addrSet("dns4", nftables.TypeIPAddr, g.DNS4); err != nil {
		return nil, err
	}
	if err := addrSet("dns6", nftables.TypeIP6Addr, g.DNS6); err != nil {
		return nil, err
	}
	return sets, nil
}

func guardRules(c *nftables.Conn, t *nftables.Table, g Guard, sets map[string]*nftables.Set) {
	accept := nftables.ChainPolicyAccept
	out := c.AddChain(&nftables.Chain{Name: "out", Table: t, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookOutput,
		Priority: nftables.ChainPriorityRef(nftables.ChainPriority(guardPriority)), Policy: &accept})
	app := c.AddChain(&nftables.Chain{Name: "app", Table: t})
	jump := &expr.Verdict{Kind: expr.VerdictJump, Chain: "app"}
	c.AddRule(&nftables.Rule{Table: t, Chain: out, Exprs: []expr.Any{
		load(expr.MetaKeySKUID),
		&expr.Byteorder{SourceRegister: 1, DestRegister: 1, Op: expr.ByteorderHton, Len: 4, Size: 4},
		lookup(sets["apps"]),
		jump,
	}})
	uid := func(n uint32) []expr.Any {
		return []expr.Any{load(expr.MetaKeySKUID), eq(binaryutil.NativeEndian.PutUint32(n))}
	}
	c.AddRule(&nftables.Rule{Table: t, Chain: out, Exprs: append(uid(aidMedia), jump)})
	c.AddRule(&nftables.Rule{Table: t, Chain: out, Exprs: append(uid(aidSystem), load(expr.MetaKeyL4PROTO), eq([]byte{udp}), jump)})
	for _, r := range g.rules() {
		c.AddRule(&nftables.Rule{Table: t, Chain: app, Exprs: guardExprs(r, sets)})
	}
}
