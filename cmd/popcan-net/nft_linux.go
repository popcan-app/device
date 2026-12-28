//go:build linux

package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"slices"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/google/nftables/xt"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"
)

const (
	natRangeProtoSpecified = 0x2
	ipsDstNAT              = 0x20
	ctReply                = 1
	elementsPart           = 500
	changeSize             = 8 << 20
)

// A change is sent whole, and all its answers wait before the first is read.
func netfilter() (*nftables.Conn, error) {
	return nftables.New(nftables.WithSockOptions(func(c *netlink.Conn) error {
		return errors.Join(c.SetWriteBuffer(changeSize), c.SetReadBuffer(changeSize))
	}))
}

func ifname(n string) []byte {
	b := make([]byte, unix.IFNAMSIZ)
	copy(b, n)
	return b
}

func load(key expr.MetaKey) *expr.Meta { return &expr.Meta{Key: key, Register: 1} }

func eq(data []byte) *expr.Cmp { return &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: data} }

func ne(data []byte) *expr.Cmp { return &expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: data} }

func dport() *expr.Payload { return portAt(2) }

func portAt(offset uint32) *expr.Payload { return bytesAt(offset, 2) }

func bytesAt(offset uint32, n int) *expr.Payload {
	return &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: offset, Len: uint32(n)}
}

func masked(mask, xor uint32) *expr.Bitwise {
	return &expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4,
		Mask: binaryutil.NativeEndian.PutUint32(mask), Xor: binaryutil.NativeEndian.PutUint32(xor)}
}

func uidRange(first, last uint32) []expr.Any {
	return []expr.Any{load(expr.MetaKeySKUID), &expr.Byteorder{SourceRegister: 1, DestRegister: 1, Op: expr.ByteorderHton, Len: 4, Size: 4},
		&expr.Cmp{Op: expr.CmpOpGte, Register: 1, Data: binaryutil.BigEndian.PutUint32(first)},
		&expr.Cmp{Op: expr.CmpOpLte, Register: 1, Data: binaryutil.BigEndian.PutUint32(last)}}
}

type env struct {
	sets  map[string]*nftables.Set
	progs map[string]int
}

func exprs(r rule, e env) ([]expr.Any, error) {
	var out []expr.Any
	for _, s := range r {
		switch s.op {
		case opNfproto:
			p := byte(unix.NFPROTO_IPV4)
			if s.n == v6 {
				p = unix.NFPROTO_IPV6
			}
			out = append(out, load(expr.MetaKeyNFPROTO), eq([]byte{p}))
		case opL4proto:
			out = append(out, load(expr.MetaKeyL4PROTO), eq([]byte{byte(s.n)}))
		case opDport:
			out = append(out, dport(), eq(binaryutil.BigEndian.PutUint16(uint16(s.n))))
		case opSport:
			out = append(out, portAt(0), eq(binaryutil.BigEndian.PutUint16(uint16(s.n))))
		case opAbout4:
			out = append(out, portAt(about4), eq(binaryutil.BigEndian.PutUint16(uint16(s.n))))
		case opAbout6:
			out = append(out, portAt(about6), eq(binaryutil.BigEndian.PutUint16(uint16(s.n))))
		case opSetZone:
			out = append(out, &expr.Immediate{Register: 1, Data: binaryutil.NativeEndian.PutUint16(uint16(s.n))},
				&expr.Ct{Key: expr.CtKeyZONE, Register: 1, SourceRegister: true})
		case opSYN:
			out = append(out, &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 13, Len: 1},
				&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 1, Mask: []byte{0x17}, Xor: []byte{0}}, eq([]byte{0x02}))
		case opLed:
			out = append(out, &expr.Ct{Register: 1, Key: expr.CtKeySTATUS}, masked(ipsDstNAT, 0), eq(binaryutil.NativeEndian.PutUint32(ipsDstNAT)))
		case opNotHome:
			out = append(out, &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 16, Len: 4}, ne([]byte{127, 0, 0, 1}))
		case opDportNot:
			out = append(out, dport(), ne(binaryutil.BigEndian.PutUint16(uint16(s.n))))
		case opIifLo:
			out = append(out, load(expr.MetaKeyIIFNAME), eq(ifname("lo")))
		case opOifLo:
			out = append(out, load(expr.MetaKeyOIFNAME), eq(ifname("lo")))
		case opOifNotLo:
			out = append(out, load(expr.MetaKeyOIFNAME), ne(ifname("lo")))
		case opMarkBit:
			out = append(out, load(expr.MetaKeyMARK), masked(markBit, 0), eq(binaryutil.NativeEndian.PutUint32(markBit)))
		case opCtMark:
			out = append(out, &expr.Ct{Register: 1, Key: expr.CtKeyMARK}, masked(ctMarkMask, 0), eq(binaryutil.NativeEndian.PutUint32(s.n)))
		case opSkuid:
			out = append(out, load(expr.MetaKeySKUID), eq(binaryutil.NativeEndian.PutUint32(s.n)))
		case opVmap:
			set, ok := e.sets[s.s]
			if !ok {
				return nil, fmt.Errorf("no map %s", s.s)
			}
			out = append(out, load(expr.MetaKeySKUID), &expr.Lookup{SourceRegister: 1, SetName: set.Name, SetID: set.ID, IsDestRegSet: true, DestRegister: 0})
		case opRedirect:
			out = append(out, &expr.Immediate{Register: 1, Data: binaryutil.BigEndian.PutUint16(uint16(s.n))},
				&expr.Redir{RegisterProtoMin: 1, Flags: natRangeProtoSpecified})
		case opTProxy4, opTProxy6:
			fam, addr := byte(nftables.TableFamilyIPv4), net.IPv4(127, 0, 0, 1).To4()
			if s.op == opTProxy6 {
				fam, addr = byte(nftables.TableFamilyIPv6), net.IPv6loopback
			}
			out = append(out, &expr.Immediate{Register: 1, Data: addr},
				&expr.Immediate{Register: 2, Data: binaryutil.BigEndian.PutUint16(uint16(s.n))},
				&expr.TProxy{Family: fam, TableFamily: byte(nftables.TableFamilyINet), RegAddr: 1, RegPort: 2})
		case opSetCtMark:
			out = append(out, &expr.Ct{Register: 1, Key: expr.CtKeyMARK}, masked(^uint32(ctMarkMask), s.n),
				&expr.Ct{Register: 1, Key: expr.CtKeyMARK, SourceRegister: true})
		case opSetMarkBit:
			out = append(out, load(expr.MetaKeyMARK), masked(^uint32(markBit), markBit),
				&expr.Meta{Key: expr.MetaKeyMARK, Register: 1, SourceRegister: true})
		case opForeign:
			out = append(out, &expr.Fib{Register: 1, FlagSADDR: true, ResultADDRTYPE: true}, ne(binaryutil.NativeEndian.PutUint32(unix.RTN_LOCAL)))
		case opSetEcho:
			out = append(out, load(expr.MetaKeyMARK), masked(^uint32(echoBit), echoBit),
				&expr.Meta{Key: expr.MetaKeyMARK, Register: 1, SourceRegister: true})
		case opStrayReset:
			out = append(out, &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 13, Len: 1},
				&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 1, Mask: []byte{0x04}, Xor: []byte{0}}, eq([]byte{0x04}),
				&expr.Ct{Register: 1, Key: expr.CtKeySTATE}, masked(expr.CtStateBitINVALID, 0), ne(binaryutil.NativeEndian.PutUint32(0)))
		case opResumed:
			out = append(out, &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 13, Len: 1},
				&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 1, Mask: []byte{0x06}, Xor: []byte{0}}, eq([]byte{0}),
				&expr.Ct{Register: 1, Key: expr.CtKeySTATE}, masked(expr.CtStateBitNEW|expr.CtStateBitINVALID, 0), ne(binaryutil.NativeEndian.PutUint32(0)))
		case opAnyApp:
			out = append(out, uidRange(firstAppUID, ^uint32(0))...)
		case opEcho:
			out = append(out, load(expr.MetaKeyMARK), masked(echoBit, 0), eq(binaryutil.NativeEndian.PutUint32(echoBit)))
		case opFromLoop4:
			out = append(out, load(expr.MetaKeyNFPROTO), eq([]byte{unix.NFPROTO_IPV4}),
				&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 12, Len: 1}, eq([]byte{127}))
		case opFromLoop6:
			out = append(out, load(expr.MetaKeyNFPROTO), eq([]byte{unix.NFPROTO_IPV6}),
				&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 8, Len: 16}, eq(net.IPv6loopback))
		case opReply:
			out = append(out, &expr.Ct{Register: 1, Key: expr.CtKeyDIRECTION}, eq([]byte{ctReply}))
		case opAnyRoute:
			out = append(out, &expr.Ct{Register: 1, Key: expr.CtKeyMARK}, masked(ctMarkMask, 0), ne(binaryutil.NativeEndian.PutUint32(0)))
		case opGroup4Not:
			out = append(out, bytesAt(4, len(mdns4)), ne(mdns4))
		case opGroup6:
			out = append(out, bytesAt(8, len(mdns6)), eq(mdns6))
		case opNeighbours:
			out = append(out, bytesAt(8, len(neighbours)), eq(neighbours))
		case opMLD2:
			out = append(out, bytesAt(0, 1), eq([]byte{mldReport2}))
		case opMLD1:
			out = append(out, bytesAt(0, 1), &expr.Cmp{Op: expr.CmpOpGte, Register: 1, Data: []byte{mldReport1}}, &expr.Cmp{Op: expr.CmpOpLte, Register: 1, Data: []byte{mldDone}})
		case opReject:
			out = append(out, &expr.Reject{Type: unix.NFT_REJECT_ICMPX_UNREACH, Code: unix.NFT_REJECT_ICMPX_PORT_UNREACH})
		case opRejectTCP:
			out = append(out, &expr.Reject{Type: unix.NFT_REJECT_TCP_RST})
		case opAccept:
			out = append(out, &expr.Verdict{Kind: expr.VerdictAccept})
		case opDrop:
			out = append(out, &expr.Verdict{Kind: expr.VerdictDrop})
		case opJump:
			out = append(out, &expr.Verdict{Kind: expr.VerdictJump, Chain: s.s})
		case opGoto:
			out = append(out, &expr.Verdict{Kind: expr.VerdictGoto, Chain: s.s})
		case opOwned:
			out = append(out, load(expr.MetaKeySKUID), &expr.Cmp{Op: expr.CmpOpGte, Register: 1, Data: []byte{0, 0, 0, 0}})
		case opApps:
			out = append(out, uidRange(firstAppUID, lastAppUID)...)
		case opIsolated:
			out = append(out, uidRange(firstIsolatedUID, lastIsolatedUID)...)
		case opLocal:
			out = append(out, &expr.Fib{Register: 1, FlagDADDR: true, ResultADDRTYPE: true}, eq(binaryutil.NativeEndian.PutUint32(unix.RTN_LOCAL)))
		case opBPF:
			fd, ok := e.progs[s.s]
			if !ok || fd <= 0 {
				return nil, fmt.Errorf("no bpf program %s", s.s)
			}
			info := xt.Unknown(xtBPFInfo(fd))
			out = append(out, &expr.Match{Name: "bpf", Rev: 1, Info: &info})
		case opRejectPort:
			code := uint8(3)
			if s.n == v6 {
				code = 4
			}
			out = append(out, &expr.Reject{Type: unix.NFT_REJECT_ICMP_UNREACH, Code: code})
		default:
			return nil, fmt.Errorf("unknown statement %d", s.op)
		}
	}
	return out, nil
}

var (
	chainTypes = map[string]nftables.ChainType{hNat: nftables.ChainTypeNAT, hMgl: nftables.ChainTypeRoute, hFlt: nftables.ChainTypeFilter}
	chainHooks = map[string]*nftables.ChainHook{"output": nftables.ChainHookOutput, "input": nftables.ChainHookInput, "prerouting": nftables.ChainHookPrerouting, "postrouting": nftables.ChainHookPostrouting}
)

func table() *nftables.Table {
	return &nftables.Table{Name: tableName, Family: nftables.TableFamilyINet}
}

func applyMasquerade(oif, saddr string) error {
	c, err := netfilter()
	if err != nil {
		return err
	}
	t := c.AddTable(&nftables.Table{
		Name:   "popcan",
		Family: nftables.TableFamilyIPv4,
	})
	accept := nftables.ChainPolicyAccept
	ch := c.AddChain(&nftables.Chain{
		Name:     "postrouting",
		Table:    t,
		Type:     nftables.ChainTypeNAT,
		Hooknum:  nftables.ChainHookPostrouting,
		Priority: nftables.ChainPriorityNATSource,
		Policy:   &accept,
	})
	var exprs []expr.Any
	if saddr != "" {
		pfx, err := netip.ParsePrefix(saddr)
		if err != nil || !pfx.Addr().Is4() {
			return fmt.Errorf("masquerade source %q must be an IPv4 CIDR", saddr)
		}
		bits := pfx.Bits()
		var maskVal uint32
		if bits > 0 {
			maskVal = ^uint32(0) << (32 - bits)
		}
		addr4 := pfx.Masked().Addr().As4()
		exprs = append(exprs,
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 12, Len: 4},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: binaryutil.BigEndian.PutUint32(maskVal), Xor: make([]byte, 4)},
			eq(addr4[:]),
		)
	}
	exprs = append(exprs, load(expr.MetaKeyOIFNAME), eq(ifname(oif)), &expr.Masq{})
	c.AddRule(&nftables.Rule{Table: t, Chain: ch, Exprs: exprs})
	return c.Flush()
}

func batch(c *nftables.Conn, t *nftables.Table, rs Ruleset, progs map[string]int) error {
	sets := map[string]*nftables.Set{}
	for _, m := range rs.Maps {
		set := &nftables.Set{Table: t, Name: m.name, IsMap: true, KeyType: nftables.TypeUID, DataType: nftables.TypeVerdict, KeyByteOrder: binaryutil.NativeEndian}
		if err := c.AddSet(set, nil); err != nil {
			return err
		}
		sets[m.name] = set
	}
	chains := addChains(c, t, rs.Chains)
	for _, m := range rs.Maps {
		var els []nftables.SetElement
		for _, e := range m.elements {
			v := &expr.Verdict{Kind: expr.VerdictAccept}
			if e.chain != "" {
				v = &expr.Verdict{Kind: expr.VerdictGoto, Chain: e.chain}
			}
			els = append(els, nftables.SetElement{Key: binaryutil.NativeEndian.PutUint32(e.uid), VerdictData: v})
		}
		for part := range slices.Chunk(els, elementsPart) {
			if err := c.SetAddElements(sets[m.name], part); err != nil {
				return err
			}
		}
	}
	return addRules(c, t, rs.Chains, chains, env{sets: sets, progs: progs})
}

func addChains(c *nftables.Conn, t *nftables.Table, chains []chain) map[string]*nftables.Chain {
	out := map[string]*nftables.Chain{}
	for _, ch := range chains {
		nc := &nftables.Chain{Name: ch.name, Table: t}
		if ch.hook != "" {
			accept := nftables.ChainPolicyAccept
			nc.Type, nc.Hooknum, nc.Priority, nc.Policy = chainTypes[ch.kind], chainHooks[ch.hook], nftables.ChainPriorityRef(nftables.ChainPriority(ch.priority)), &accept
		}
		out[ch.name] = c.AddChain(nc)
	}
	return out
}

func addRules(c *nftables.Conn, t *nftables.Table, chains []chain, added map[string]*nftables.Chain, e env) error {
	for _, ch := range chains {
		for _, r := range ch.rules {
			ex, err := exprs(r, e)
			if err != nil {
				return err
			}
			c.AddRule(&nftables.Rule{Table: t, Chain: added[ch.name], Exprs: ex})
		}
	}
	return nil
}

func dnsTables() []*nftables.Table {
	return []*nftables.Table{{Name: dnsTable, Family: nftables.TableFamilyIPv4}, {Name: dnsTable, Family: nftables.TableFamilyIPv6}}
}

func dnsBatch(c *nftables.Conn, d *DNSRules, progs map[string]int) error {
	for i, t := range dnsTables() {
		c.AddTable(t)
		chains := d.V4
		if i == 1 {
			chains = d.V6
		}
		if err := addRules(c, t, chains, addChains(c, t, chains), env{progs: progs}); err != nil {
			return err
		}
	}
	return nil
}

func loadProgs(ps []Prog) (map[string]int, func(), error) {
	fds := map[string]int{}
	closeAll := func() {
		for _, fd := range fds {
			unix.Close(fd)
		}
	}
	for _, p := range ps {
		fd, err := loadUIDProgram(p)
		if err != nil {
			closeAll()
			return nil, nil, fmt.Errorf("bpf %s: %w", p.Name, err)
		}
		fds[p.Name] = fd
	}
	return fds, closeAll, nil
}

func applyTable(rs Ruleset) error {
	progs, closeProgs, err := loadProgs(rs.Progs)
	if err != nil {
		return err
	}
	defer closeProgs()
	refusal := changeInPlace(rs, progs)
	if refusal == nil {
		return nil
	}
	c, err := netfilter()
	if err != nil {
		return err
	}
	for _, t := range ourTables() {
		c.AddTable(t)
		c.DelTable(t)
	}
	if err := addAll(c, rs, progs); err != nil {
		return err
	}
	if err := c.Flush(); err != nil {
		return err
	}
	log.Printf("rules replaced as a whole, a change in place failed: %v", refusal)
	return nil
}

func ourTables() []*nftables.Table { return append(dnsTables(), table()) }

func addKept(c *nftables.Conn, rs Ruleset, progs map[string]int) error {
	if len(rs.Kept) == 0 {
		return nil
	}
	t := c.AddTable(&nftables.Table{Name: keptTable, Family: nftables.TableFamilyINet})
	chains := addChains(c, t, rs.Kept)
	for _, ch := range chains {
		c.FlushChain(ch)
	}
	return addRules(c, t, rs.Kept, chains, env{progs: progs})
}

func addAll(c *nftables.Conn, rs Ruleset, progs map[string]int) error {
	if err := addKept(c, rs, progs); err != nil {
		return err
	}
	if rs.routed() {
		t := table()
		c.AddTable(t)
		if err := batch(c, t, rs, progs); err != nil {
			return err
		}
	}
	if rs.DNS != nil {
		return dnsBatch(c, rs.DNS, progs)
	}
	return nil
}

// The chains of a deleted table keep their rules, but not the elements of their
// maps, until the kernel has unhooked them one by one, and refuse connections
// the new rules let through. So chains and maps that are still wanted stay and
// are emptied and filled in one step: a packet that is among the old rules at
// that moment finds its owner in the map all the same. The rest goes after it,
// once it holds no rules.
func changeInPlace(rs Ruleset, progs map[string]int) error {
	c, err := netfilter()
	if err != nil {
		return err
	}
	wanted := map[nftables.TableFamily][]chain{nftables.TableFamilyINet: rs.Chains}
	if rs.DNS != nil {
		wanted[nftables.TableFamilyIPv4], wanted[nftables.TableFamilyIPv6] = rs.DNS.V4, rs.DNS.V6
	}
	var tables []*nftables.Table
	var chains []*nftables.Chain
	for _, t := range ourTables() {
		there, idle, err := empty(c, t, wanted[t.Family], rs.Maps)
		if err != nil {
			return err
		}
		if there && len(wanted[t.Family]) == 0 {
			tables = append(tables, t)
		} else {
			chains = append(chains, idle...)
		}
	}
	if err := addAll(c, rs, progs); err != nil {
		return err
	}
	if err := c.Flush(); err != nil {
		return err
	}
	for _, t := range tables {
		c.DelTable(t)
	}
	for _, ch := range chains {
		c.DelChain(ch)
	}
	if err := c.Flush(); err != nil {
		log.Printf("the rules are in place, what they no longer need stays without rules: %v", err)
	}
	return nil
}

func empty(c *nftables.Conn, t *nftables.Table, wanted []chain, maps []vmap) (there bool, idle []*nftables.Chain, err error) {
	tables, err := c.ListTablesOfFamily(t.Family)
	if err != nil || !slices.ContainsFunc(tables, func(o *nftables.Table) bool { return o.Name == t.Name }) {
		return false, nil, err
	}
	sets, err := c.GetSets(t)
	if err != nil {
		return false, nil, err
	}
	chains, err := c.ListChainsOfTableFamily(t.Family)
	if err != nil {
		return false, nil, err
	}
	c.FlushTable(t)
	for _, s := range sets {
		if slices.ContainsFunc(maps, func(m vmap) bool { return m.name == s.Name }) {
			c.FlushSet(s)
		} else {
			c.DelSet(s)
		}
	}
	for _, ch := range chains {
		if ch.Table.Name != t.Name {
			continue
		}
		i := slices.IndexFunc(wanted, func(w chain) bool { return w.name == ch.Name })
		switch {
		case i >= 0 && ch.Hooknum != nil && wanted[i].hook == "":
			return false, nil, fmt.Errorf("chain %s has a hook", ch.Name)
		case i < 0 && ch.Hooknum != nil:
			idle = append(idle, ch)
		case i < 0:
			c.DelChain(ch)
		}
	}
	return true, idle, nil
}

type present struct{ routed, dns, kept bool }

func tablesPresent() (present, error) {
	c, err := netfilter()
	if err != nil {
		return present{}, err
	}
	tables, err := c.ListTables()
	if err != nil {
		return present{}, err
	}
	has := func(name string, fam nftables.TableFamily) bool {
		return slices.ContainsFunc(tables, func(t *nftables.Table) bool { return t.Name == name && t.Family == fam })
	}
	return present{
		routed: has(tableName, nftables.TableFamilyINet),
		dns:    has(dnsTable, nftables.TableFamilyIPv4) && has(dnsTable, nftables.TableFamilyIPv6),
		kept:   has(keptTable, nftables.TableFamilyINet),
	}, nil
}

// The kernel checks the rules behind this one, but no packet of an app meets them.
func passAll(c *nftables.Conn, ch *nftables.Chain) {
	c.AddRule(&nftables.Rule{Table: ch.Table, Chain: ch, Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictAccept}}})
}

func probeRule(rs ...rule) bool {
	c, err := netfilter()
	if err != nil {
		return false
	}
	t := &nftables.Table{Name: "popcan_probe", Family: nftables.TableFamilyINet}
	c.AddTable(t)
	c.DelTable(t)
	c.AddTable(t)
	accept := nftables.ChainPolicyAccept
	nat := c.AddChain(&nftables.Chain{Name: "nat", Table: t, Type: nftables.ChainTypeNAT, Hooknum: nftables.ChainHookOutput, Priority: nftables.ChainPriorityNATDest, Policy: &accept})
	pre := c.AddChain(&nftables.Chain{Name: "pre", Table: t, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookPrerouting, Priority: nftables.ChainPriorityMangle, Policy: &accept})
	raw := c.AddChain(&nftables.Chain{Name: "raw", Table: t, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookOutput, Priority: nftables.ChainPriorityRef(zonePrio), Policy: &accept})
	for _, ch := range []*nftables.Chain{nat, pre, raw} {
		passAll(c, ch)
	}
	for _, r := range rs {
		ch := nat
		for _, s := range r {
			if s.op == opSetZone || s.op == opLed {
				ch = raw
			}
			if s.op == opTProxy4 || s.op == opTProxy6 {
				ch = pre
			}
		}
		ex, err := exprs(r, env{})
		if err != nil {
			return false
		}
		c.AddRule(&nftables.Rule{Table: t, Chain: ch, Exprs: ex})
	}
	ok := c.Flush() == nil
	c.DelTable(t)
	_ = c.Flush()
	return ok
}

func probe() Caps {
	var c Caps
	c.Redirect = probeRule(rule{{op: opSkuid, n: firstAppUID}, {op: opNfproto, n: v4}, {op: opL4proto, n: tcp}, {op: opRedirect, n: 9}})
	c.TProxy = probeRule(
		rule{{op: opSetCtMark, n: ctMarkStep}, {op: opSetMarkBit}},
		rule{{op: opIifLo}, {op: opMarkBit}, {op: opCtMark, n: ctMarkStep}, {op: opNfproto, n: v4}, {op: opL4proto, n: udp}, {op: opTProxy4, n: 9}, {op: opAccept}})
	six := []rule{{{op: opNfproto, n: v6}, {op: opL4proto, n: tcp}, {op: opRedirect, n: 9}}}
	if c.TProxy {
		six = append(six, rule{{op: opNfproto, n: v6}, {op: opL4proto, n: udp}, {op: opTProxy6, n: 9}})
	}
	c.IPv6 = c.Redirect && probeRule(six...)
	c.Zones = probeRule(answersZone(9, v4, v6)...)
	c.Led = probeRule(ledTo(9, stmt{op: opRejectTCP}))
	c.DNS = c.Redirect && probeDNS() == nil
	c.Owners = c.DNS || c.Redirect && probeOwners() == nil
	if f, err := os.OpenFile(cutTimeout, os.O_WRONLY, 0); err == nil {
		f.Close()
		c.Timeout = true
	}
	return c
}

func probeDNS() error {
	tags, err := bpfObjGet(cookieTagMap, bpfFRdonly)
	if err != nil {
		return fmt.Errorf("%s: %w", cookieTagMap, err)
	}
	unix.Close(tags)
	return probeOwners()
}

func probeOwners() error {
	rules := dnsRules(9, Caps{Redirect: true}, false)
	prog, err := loadUIDProgram(Prog{UIDs: []uint32{firstAppUID}, Rest: true, Isolated: true, Tagged: true})
	if err != nil {
		return err
	}
	defer unix.Close(prog)
	c, err := netfilter()
	if err != nil {
		return err
	}
	t := &nftables.Table{Name: "popcan_probe", Family: nftables.TableFamilyIPv4}
	c.AddTable(t)
	c.DelTable(t)
	c.AddTable(t)
	accept := nftables.ChainPolicyAccept
	ch := c.AddChain(&nftables.Chain{Name: "nat", Table: t, Type: nftables.ChainTypeNAT, Hooknum: nftables.ChainHookOutput, Priority: nftables.ChainPriorityNATDest, Policy: &accept})
	passAll(c, ch)
	ex, err := exprs(rules[len(rules)-1], env{progs: map[string]int{progDNS: prog}})
	if err != nil {
		return err
	}
	c.AddRule(&nftables.Rule{Table: t, Chain: ch, Exprs: ex})
	err = c.Flush()
	c.DelTable(t)
	_ = c.Flush()
	return err
}
