package main

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type guardKernel interface {
	applyGuard(Guard) error
	guardPresent() (bool, error)
	interfaces() ([]Iface, error)
	routeMain(from, to []netip.Prefix) error
	refuseBinds(ports []int) error
	evict(ports []int) error
}

type guardian struct {
	k         guardKernel
	path      string
	container Container
	cfg       GuardConfig
	guard     Guard
	kept      []int
	applied   bool
	err       error
	binds     bool
	bound     []int
	logf      func(format string, a ...any)
}

func loadGuardConfig(path string) (GuardConfig, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return GuardConfig{Ports: []int{}}, nil
	}
	if err != nil {
		return GuardConfig{Ports: []int{}}, err
	}
	return decodeGuardConfig(b)
}

func loadState(path string) State {
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	s, err := decodeState(b)
	if err != nil {
		return State{}
	}
	return s
}

func writeFileAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".guard-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func keepPorts(kept, now []int) []int {
	for _, p := range now {
		if i := slices.Index(kept, p); i >= 0 {
			kept = slices.Delete(kept, i, i+1)
		}
		kept = append(kept, p)
	}
	for len(kept) > maxGuardPorts {
		i := slices.IndexFunc(kept, func(p int) bool { return !slices.Contains(now, p) })
		if i < 0 {
			break
		}
		kept = slices.Delete(kept, i, i+1)
	}
	return kept
}

func (g *guardian) syncBinds(ports []int) {
	if g.binds && slices.Equal(ports, g.bound) {
		return
	}
	err := g.k.refuseBinds(ports)
	if err != nil {
		if g.binds || g.bound == nil {
			g.logf("guard: refuse binds: %v", err)
		}
		g.binds, g.bound = false, ports
		return
	}
	g.binds, g.bound = true, slices.Clone(ports)
	if err := g.k.evict(ports); err != nil {
		g.logf("guard: evict: %v", err)
	}
}

func (g *guardian) sync(s State, force bool) {
	g.kept = keepPorts(g.kept, listenerPorts(s))
	next, err := buildGuard(g.container, g.cfg, g.kept)
	if err != nil {
		g.err = err
		g.logf("guard: %v", err)
		return
	}
	g.syncBinds(next.Ports)
	if !force && g.applied && g.err == nil && guardEqual(next, g.guard) {
		present, perr := g.k.guardPresent()
		if perr == nil && present {
			return
		}
		g.logf("guard: table missing, restoring")
	}
	g.guard = next
	g.err = g.k.applyGuard(next)
	g.applied = true
	if g.err != nil {
		g.logf("guard: %v", g.err)
	}
}

func runtimeName(n string) bool {
	d, ok := strings.CutPrefix(n, "eth")
	return ok && d != "" && strings.Trim(d, "0123456789") == ""
}

func mergeContainer(c Container, live []Iface) Container {
	out := Container{DNS: c.DNS}
	nets := 0
	for _, i := range c.Interfaces {
		out.Interfaces = append(out.Interfaces, Iface{Name: i.Name, Prefixes: slices.Clone(i.Prefixes)})
		nets += len(i.Prefixes)
	}
	for _, l := range live {
		at := slices.IndexFunc(out.Interfaces, func(i Iface) bool { return i.Name == l.Name })
		if at < 0 {
			if !runtimeName(l.Name) || len(out.Interfaces) >= maxGuardIfaces {
				continue
			}
			out.Interfaces = append(out.Interfaces, Iface{Name: l.Name})
			at = len(out.Interfaces) - 1
		}
		for _, s := range l.Prefixes {
			p, err := netip.ParsePrefix(s)
			if err != nil || nets >= maxGuardNets {
				continue
			}
			m := p.Masked().String()
			if !slices.Contains(out.Interfaces[at].Prefixes, m) {
				out.Interfaces[at].Prefixes = append(out.Interfaces[at].Prefixes, m)
				nets++
			}
		}
	}
	return out
}

func mainRules(c Container, live []Iface) (from, to []netip.Prefix) {
	for _, l := range live {
		if !slices.ContainsFunc(c.Interfaces, func(i Iface) bool { return i.Name == l.Name }) {
			continue
		}
		for _, s := range l.Prefixes {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				continue
			}
			a := p.Addr().Unmap()
			if a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() || a.IsUnspecified() || p.Bits() == 0 {
				continue
			}
			from = append(from, netip.PrefixFrom(a, a.BitLen()))
			to = append(to, netip.PrefixFrom(a, p.Bits()).Masked())
		}
	}
	slices.SortFunc(from, netip.Prefix.Compare)
	slices.SortFunc(to, netip.Prefix.Compare)
	return slices.Compact(from), slices.Compact(to)
}

func (g *guardian) refresh() {
	live, err := g.k.interfaces()
	if err != nil {
		g.logf("guard: interfaces: %v", err)
		return
	}
	g.container = mergeContainer(g.container, live)
	if err := g.k.routeMain(mainRules(g.container, live)); err != nil {
		g.logf("guard: main table rules: %v", err)
	}
}

func portListed(list string, port int) bool {
	for r := range strings.SplitSeq(list, ",") {
		lo, hi, ok := strings.Cut(strings.TrimSpace(r), "-")
		if !ok {
			hi = lo
		}
		a, err1 := strconv.Atoi(lo)
		b, err2 := strconv.Atoi(hi)
		if err1 == nil && err2 == nil && port >= a && port <= b {
			return true
		}
	}
	return false
}

func guardEqual(a, b Guard) bool {
	return slices.Equal(a.Ports, b.Ports) && slices.Equal(a.Interfaces, b.Interfaces) && slices.Equal(a.Nets4, b.Nets4) &&
		slices.Equal(a.Nets6, b.Nets6) && slices.Equal(a.DNS4, b.DNS4) && slices.Equal(a.DNS6, b.DNS6)
}

func (g *guardian) set(raw json.RawMessage, s State) (guardStatus, *failure) {
	cfg, err := decodeGuardConfig(raw)
	if err != nil {
		return guardStatus{}, &failure{"bad_params", err.Error()}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return guardStatus{}, &failure{"internal", err.Error()}
	}
	if err := writeFileAtomic(g.path, b); err != nil {
		return guardStatus{}, &failure{"internal", "persist: " + err.Error()}
	}
	g.cfg = cfg
	g.sync(s, true)
	return g.status(), nil
}

func (g *guardian) status() guardStatus {
	err := g.err
	if !g.applied && err == nil {
		err = errors.New("not applied yet")
	}
	st := g.guard.status(g.cfg, err)
	st.Binds = g.binds
	return st
}
