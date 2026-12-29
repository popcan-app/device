package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
)

const (
	maxLine   = maxStateSize + 4096
	maxNetIDs = 64
)

type kernel interface {
	apply(Ruleset) error
	repair(Ruleset) (bool, error)
	flushDNS(netIDs []int) error
	dnsReady() bool
	destroy(match func(sock) bool) (int, error)
}

type daemon struct {
	mu      sync.Mutex
	k       kernel
	caps    Caps
	path    string
	state   State
	applied State
	noted   []byte
	err     error
	logf    func(format string, a ...any)
	g       *guardian
	clients map[chan struct{}]bool
	log     journal
}

// steered tells whether a listener or a rule of Popcan may refuse what uid sends.
func (d *daemon) steered(uid uint32) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state.steers(uid)
}

type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type reply struct {
	ID     json.RawMessage `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result any             `json:"result,omitempty"`
	Error  *failure        `json:"error,omitempty"`
}

type status struct {
	Available Caps     `json:"available"`
	Applied   bool     `json:"applied"`
	Error     string   `json:"error,omitempty"`
	Routes    []string `json:"routes"`
	UIDs      int      `json:"uids"`
	Resolver  bool     `json:"resolver"`
	Held      []uint32 `json:"held,omitempty"`
}

func (d *daemon) read(path string) (State, bool) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false
	}
	s, bad := State{}, err
	if err == nil {
		s, bad = decodeState(b)
	}
	if bad != nil {
		d.logf("ignoring %s: %v", path, bad)
		return State{}, false
	}
	return s, true
}

// load takes up where an earlier popcan-net was stopped, also between a new
// state and the end of the connections it closes.
func (d *daemon) load() {
	d.mu.Lock()
	defer d.mu.Unlock()
	numbers := State{Routes: d.numbers()}
	s, _ := d.read(d.path)
	d.state = numbered(s, numbers)
	d.applied = d.state
	if s, ok := d.read(d.appliedPath()); ok {
		d.applied = numbered(s, d.state, numbers)
	}
	if d.err = d.change(); d.err != nil {
		d.logf("apply: %v", d.err)
	}
}

func (d *daemon) appliedPath() string {
	return filepath.Join(filepath.Dir(d.path), "applied.json")
}

func (d *daemon) numbersPath() string {
	return filepath.Join(filepath.Dir(d.path), "numbers.json")
}

func (d *daemon) numbers() []Route {
	b, err := os.ReadFile(d.numbersPath())
	by := map[string]int{}
	if err != nil || json.Unmarshal(b, &by) != nil {
		return nil
	}
	var out []Route
	for id, n := range by {
		if n > 0 && n <= ctMarkMask/ctMarkStep {
			out = append(out, Route{ID: id, number: n})
		}
	}
	return out
}

func (d *daemon) save(s State) error {
	b, err := s.encode()
	if err != nil {
		return err
	}
	by := map[string]int{}
	for _, r := range s.Routes {
		by[r.ID] = r.number
	}
	n, err := json.Marshal(by)
	if err != nil {
		return err
	}
	if err := replace(d.numbersPath(), n); err != nil {
		return err
	}
	return replace(d.path, b)
}

func replace(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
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

func (d *daemon) status() status {
	st := status{Available: d.caps, Applied: d.err == nil, Routes: []string{}, UIDs: len(d.state.UIDs), Resolver: d.state.DNS != nil && d.state.DNS.Resolver, Held: d.state.held()}
	if d.err != nil {
		st.Error = d.err.Error()
	}
	for _, r := range d.state.Routes {
		st.Routes = append(st.Routes, r.ID)
	}
	return st
}

func (d *daemon) reconcile() {
	d.mu.Lock()
	defer d.mu.Unlock()
	defer d.tell(d.status())
	retry := d.err != nil
	if d.caps.Redirect && !d.caps.DNS && d.k.dnsReady() {
		d.caps.DNS, retry = true, true
		d.logf("available: dns=true")
	}
	fixed, err := retry, error(nil)
	if retry {
		err = d.change()
	} else {
		fixed, err = d.k.repair(compile(d.state, d.caps))
	}
	switch {
	case err == nil && fixed:
		d.logf("reconcile: rules applied")
	case err != nil && (d.err == nil || d.err.Error() != err.Error()):
		d.logf("reconcile: %v", err)
	}
	d.err = err
	d.syncGuard()
}

func (d *daemon) tell(old status) {
	if st := d.status(); st.Applied == old.Applied && st.Error == old.Error && st.Available == old.Available {
		return
	}
	for c := range d.clients {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (d *daemon) listen() (changed chan struct{}, stop func()) {
	changed = make(chan struct{}, 1)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.clients == nil {
		d.clients = map[chan struct{}]bool{}
	}
	d.clients[changed] = true
	return changed, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(d.clients, changed)
		close(changed)
	}
}

func (d *daemon) change() error {
	s, ends := leaving(d.applied, d.state)
	if ends {
		if err := d.k.apply(compile(s, d.caps)); err != nil {
			return err
		}
		if err := d.closeMoved(); err != nil {
			return err
		}
	}
	if err := d.k.apply(compile(d.state, d.caps)); err != nil {
		return err
	}
	if !ends {
		if err := d.closeMoved(); err != nil {
			return err
		}
	}
	d.applied = d.state
	if b, err := d.state.encode(); err != nil || bytes.Equal(b, d.noted) {
		return err
	} else if err := replace(d.appliedPath(), b); err != nil {
		d.logf("persist: %v", err)
	} else {
		d.noted = b
	}
	return nil
}

func (d *daemon) closeMoved() error {
	if reflect.DeepEqual(d.applied, d.state) {
		return nil
	}
	if n, err := d.k.destroy(moved(d.applied, d.state)); err != nil {
		d.logf("close moved connections: %v", err)
		return err
	} else if n > 0 {
		d.logf("closed %d connections of apps whose route or mitm changed", n)
	}
	return nil
}

func (d *daemon) syncGuard() {
	if d.g != nil {
		d.g.refresh()
		d.g.sync(d.state, false)
	}
}

func (d *daemon) call(req request) (any, *failure) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch req.Method {
	case "ping":
		return struct{}{}, nil
	case "state":
		return d.status(), nil
	case "log":
		return map[string][]logLine{"lines": d.log.lines()}, nil
	case "rules":
		return map[string]string{"text": compile(d.state, d.caps).Text()}, nil
	case "apply":
		s, err := decodeState(req.Params)
		if err != nil {
			return nil, &failure{"bad_params", err.Error()}
		}
		s = numbered(s, d.state, d.applied)
		if err := d.save(s); err != nil {
			return nil, &failure{"internal", "persist: " + err.Error()}
		}
		if d.g != nil {
			d.g.sync(s, false)
		}
		d.state = s
		if d.err = d.change(); d.err != nil {
			d.logf("apply: %v", d.err)
		}
		d.syncGuard()
		return d.status(), nil
	case "guard", "guard.set", "guard.rules":
		if d.g == nil {
			return nil, &failure{"unavailable", "no guard"}
		}
		switch req.Method {
		case "guard.set":
			st, f := d.g.set(req.Params, d.state)
			if f != nil {
				return nil, f
			}
			return st, nil
		case "guard.rules":
			return map[string]string{"text": d.g.guard.Text()}, nil
		}
		return d.g.status(), nil
	case "flushDns":
		var p struct {
			NetIDs []int `json:"netIds"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || len(p.NetIDs) > maxNetIDs {
			return nil, &failure{"bad_params", "netIds: at most 64 numbers"}
		}
		for _, n := range p.NetIDs {
			if n < 0 || n > 65535 {
				return nil, &failure{"bad_params", "netIds: 0 to 65535"}
			}
		}
		if err := d.k.flushDNS(p.NetIDs); err != nil {
			return nil, &failure{"internal", err.Error()}
		}
		return struct{}{}, nil
	}
	return nil, &failure{"unknown_method", "unknown method"}
}

func (d *daemon) handle(line []byte) []byte {
	var req request
	var rep reply
	if err := json.Unmarshal(line, &req); err != nil {
		rep.Error = &failure{"bad_request", "not a JSON object"}
	} else {
		rep.ID = req.ID
		if len(req.Params) == 0 || string(req.Params) == "null" {
			req.Params = json.RawMessage("{}")
		}
		rep.Result, rep.Error = d.call(req)
		rep.OK = rep.Error == nil
	}
	b, err := json.Marshal(rep)
	if err != nil {
		b = []byte(`{"ok":false,"error":{"code":"internal","message":"encode"}}`)
	}
	return append(b, '\n')
}

func (d *daemon) serve(rw io.ReadWriter) {
	var mu sync.Mutex
	write := func(line []byte) error {
		mu.Lock()
		defer mu.Unlock()
		_, err := rw.Write(line)
		return err
	}
	changed, stop := d.listen()
	defer stop()
	go func() {
		for range changed {
			_ = write([]byte(`{"event":"state"}` + "\n"))
		}
	}()
	sc := bufio.NewScanner(rw)
	sc.Buffer(make([]byte, 64*1024), maxLine)
	for sc.Scan() {
		if len(sc.Bytes()) == 0 {
			continue
		}
		if err := write(d.handle(sc.Bytes())); err != nil {
			return
		}
	}
}
