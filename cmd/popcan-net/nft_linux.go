//go:build linux

package main

import (
	"fmt"
	"net"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"
)

const natRangeProtoSpecified = 0x2

func ifname(n string) []byte {
	b := make([]byte, unix.IFNAMSIZ)
	copy(b, n)
	return b
}

func load(key expr.MetaKey) *expr.Meta { return &expr.Meta{Key: key, Register: 1} }

func eq(data []byte) *expr.Cmp { return &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: data} }

func ne(data []byte) *expr.Cmp { return &expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: data} }

func dport() *expr.Payload {
	return &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 2, Len: 2}
}

func masked(mask, xor uint32) *expr.Bitwise {
	return &expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4,
		Mask: binaryutil.NativeEndian.PutUint32(mask), Xor: binaryutil.NativeEndian.PutUint32(xor)}
}

func exprs(r rule, sets map[string]*nftables.Set) ([]expr.Any, error) {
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
			set, ok := sets[s.s]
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
		default:
			return nil, fmt.Errorf("unknown statement %d", s.op)
		}
	}
	return out, nil
}

var (
	chainTypes = map[string]nftables.ChainType{hNat: nftables.ChainTypeNAT, hMgl: nftables.ChainTypeRoute, hFlt: nftables.ChainTypeFilter}
	chainHooks = map[string]*nftables.ChainHook{"output": nftables.ChainHookOutput, "prerouting": nftables.ChainHookPrerouting, "postrouting": nftables.ChainHookPostrouting}
)

func table() *nftables.Table {
	return &nftables.Table{Name: tableName, Family: nftables.TableFamilyINet}
}

func batch(c *nftables.Conn, t *nftables.Table, rs Ruleset) error {
	sets := map[string]*nftables.Set{}
	for _, m := range rs.Maps {
		set := &nftables.Set{Table: t, Name: m.name, IsMap: true, KeyType: nftables.TypeUID, DataType: nftables.TypeVerdict, KeyByteOrder: binaryutil.NativeEndian}
		if err := c.AddSet(set, nil); err != nil {
			return err
		}
		sets[m.name] = set
	}
	chains := map[string]*nftables.Chain{}
	for _, ch := range rs.Chains {
		nc := &nftables.Chain{Name: ch.name, Table: t}
		if ch.hook != "" {
			accept := nftables.ChainPolicyAccept
			nc.Type, nc.Hooknum, nc.Priority, nc.Policy = chainTypes[ch.kind], chainHooks[ch.hook], nftables.ChainPriorityRef(nftables.ChainPriority(ch.priority)), &accept
		}
		chains[ch.name] = c.AddChain(nc)
	}
	for _, m := range rs.Maps {
		var els []nftables.SetElement
		for _, e := range m.elements {
			els = append(els, nftables.SetElement{Key: binaryutil.NativeEndian.PutUint32(e.uid),
				VerdictData: &expr.Verdict{Kind: expr.VerdictJump, Chain: e.chain}})
		}
		if len(els) > 0 {
			if err := c.SetAddElements(sets[m.name], els); err != nil {
				return err
			}
		}
	}
	for _, ch := range rs.Chains {
		for _, r := range ch.rules {
			ex, err := exprs(r, sets)
			if err != nil {
				return err
			}
			c.AddRule(&nftables.Rule{Table: t, Chain: chains[ch.name], Exprs: ex})
		}
	}
	return nil
}

func applyTable(rs Ruleset) error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	t := table()
	c.AddTable(t)
	c.DelTable(t)
	if !rs.empty() {
		c.AddTable(t)
		if err := batch(c, t, rs); err != nil {
			return err
		}
	}
	return c.Flush()
}

func tablePresent() (bool, error) {
	c, err := nftables.New()
	if err != nil {
		return false, err
	}
	tables, err := c.ListTablesOfFamily(nftables.TableFamilyINet)
	if err != nil {
		return false, err
	}
	for _, t := range tables {
		if t.Name == tableName {
			return true, nil
		}
	}
	return false, nil
}

func probeRule(rs ...rule) bool {
	c, err := nftables.New()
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
	for _, r := range rs {
		ch := nat
		for _, s := range r {
			if s.op == opTProxy4 || s.op == opTProxy6 {
				ch = pre
			}
		}
		ex, err := exprs(r, nil)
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
		rule{{op: opIifLo}, {op: opMarkBit}, {op: opCtMark, n: ctMarkStep}, {op: opNfproto, n: v4}, {op: opL4proto, n: udp}, {op: opTProxy4, n: 9}})
	six := []rule{{{op: opNfproto, n: v6}, {op: opL4proto, n: tcp}, {op: opRedirect, n: 9}}}
	if c.TProxy {
		six = append(six, rule{{op: opNfproto, n: v6}, {op: opL4proto, n: udp}, {op: opTProxy6, n: 9}})
	}
	c.IPv6 = c.Redirect && probeRule(six...)
	return c
}
