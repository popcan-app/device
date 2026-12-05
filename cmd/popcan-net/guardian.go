package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

type guardKernel interface {
	applyGuard(Guard) error
	guardPresent() (bool, error)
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

func (g *guardian) sync(s State, force bool) {
	g.kept = keepPorts(g.kept, listenerPorts(s))
	next, err := buildGuard(g.container, g.cfg, g.kept)
	if err != nil {
		g.err = err
		g.logf("guard: %v", err)
		return
	}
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
	return g.guard.status(g.cfg, err)
}
