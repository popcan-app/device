package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type fakeKernel struct {
	applied    []Ruleset
	fail       error
	flushed    []int
	broken     bool
	dns        bool
	socks      []sock
	killed     []sock
	destroys   int
	destroyErr error
	closing    func()
}

func (k *fakeKernel) destroy(match func(sock) bool) (int, error) {
	k.destroys++
	if k.closing != nil {
		k.closing()
	}
	if k.destroyErr != nil {
		return 0, k.destroyErr
	}
	before := len(k.killed)
	for _, s := range k.socks {
		if match(s) {
			k.killed = append(k.killed, s)
		}
	}
	return len(k.killed) - before, nil
}

func (k *fakeKernel) dnsReady() bool { return k.dns }

func (k *fakeKernel) apply(rs Ruleset) error {
	k.applied = append(k.applied, rs)
	return k.fail
}

func (k *fakeKernel) repair(rs Ruleset) (bool, error) {
	if !k.broken {
		return false, nil
	}
	k.broken = false
	return true, k.apply(rs)
}

func (k *fakeKernel) flushDNS(ids []int) error {
	k.flushed = append(k.flushed, ids...)
	return nil
}

func TestSteers(t *testing.T) {
	listed := map[uint32]Choice{10001: {Route: "pl"}, 10002: {Route: direct}, 10003: {Route: direct, Mitm: true}, 10004: {Route: direct, DNS: true}}
	for _, tt := range []struct {
		uid  uint32
		def  *Default
		want bool
	}{
		{10001, nil, true},
		{10002, nil, false},
		{10003, nil, true},
		{10004, nil, false},
		{10005, nil, false},
		{10005, &Default{Choice: Choice{Route: direct}}, false},
		{10005, &Default{Choice: Choice{Route: "pl"}}, true},
		{10005, &Default{Reject: true}, true},
		{10002, &Default{Reject: true}, false},
		{1000, &Default{Reject: true}, false},
	} {
		s := State{UIDs: listed, Default: tt.def}
		if got := s.steers(tt.uid); got != tt.want {
			t.Errorf("uid %d with default %+v: %t", tt.uid, tt.def, got)
		}
	}
}

func TestDNSAvailableLater(t *testing.T) {
	d, k := newDaemon(t)
	if r := call(t, d, `{"method":"apply","params":{"dns":{"port":7053},"uids":{"10123":{"dns":true}}}}`); !r.OK {
		t.Fatalf("apply: %+v", r)
	}
	d.reconcile()
	if d.caps.DNS || len(k.applied) != 1 {
		t.Fatalf("dns %t after %d applies without the tag map", d.caps.DNS, len(k.applied))
	}
	k.dns = true
	d.reconcile()
	if !d.caps.DNS || len(k.applied) != 2 || k.applied[1].DNS == nil {
		t.Fatalf("dns %t, applies %d: the rules were not rebuilt once the tag map appeared", d.caps.DNS, len(k.applied))
	}
	var st status
	if err := json.Unmarshal(call(t, d, `{"method":"state"}`).Result.(json.RawMessage), &st); err != nil || !st.Available.DNS {
		t.Fatalf("state %+v %v", st, err)
	}
}

func newDaemon(t *testing.T) (*daemon, *fakeKernel) {
	k := &fakeKernel{}
	d := &daemon{k: k, caps: Caps{Redirect: true, TProxy: true}, path: filepath.Join(t.TempDir(), "state.json"), logf: t.Logf}
	return d, k
}

func call(t *testing.T, d *daemon, line string) reply {
	t.Helper()
	var r struct {
		reply
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(d.handle([]byte(line)), &r); err != nil {
		t.Fatal(err)
	}
	r.reply.Result = r.Result
	return r.reply
}

func TestHandle(t *testing.T) {
	tests := []struct {
		name string
		line string
		ok   bool
		code string
	}{
		{"ping", `{"id":1,"method":"ping"}`, true, ""},
		{"state", `{"id":"a","method":"state"}`, true, ""},
		{"rules", `{"method":"rules"}`, true, ""},
		{"not json", `{`, false, "bad_request"},
		{"array", `[]`, false, "bad_request"},
		{"unknown", `{"method":"exec","params":{"cmd":"sh"}}`, false, "unknown_method"},
		{"apply bad uid", `{"method":"apply","params":{"routes":[{"id":"a","tcp":1}],"uids":{"0":{"route":"a"}}}}`, false, "bad_params"},
		{"flush too many", `{"method":"flushDns","params":{"netIds":[` + strings.Repeat("1,", 64) + `1]}}`, false, "bad_params"},
		{"flush out of range", `{"method":"flushDns","params":{"netIds":[70000]}}`, false, "bad_params"},
		{"flush shell injection", `{"method":"flushDns","params":{"netIds":["1; reboot"]}}`, false, "bad_params"},
		{"flush", `{"method":"flushDns","params":{"netIds":[100,101]}}`, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, _ := newDaemon(t)
			r := call(t, d, tt.line)
			if r.OK != tt.ok {
				t.Fatalf("ok = %t, want %t (%+v)", r.OK, tt.ok, r.Error)
			}
			if !tt.ok && r.Error.Code != tt.code {
				t.Fatalf("code = %s, want %s", r.Error.Code, tt.code)
			}
		})
	}
}

func TestApplyPersistsAndReloads(t *testing.T) {
	d, k := newDaemon(t)
	r := call(t, d, `{"id":1,"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"uids":{"10123":{"route":"pl"}}}}`)
	if !r.OK {
		t.Fatalf("apply: %+v", r.Error)
	}
	if len(k.applied) != 1 || k.applied[0].empty() {
		t.Fatalf("applied %d rulesets", len(k.applied))
	}
	fi, err := os.Stat(d.path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("state mode %v, want 0600", fi.Mode().Perm())
	}
	call(t, d, `{"method":"apply","params":{"routes":[],"uids":{"1000":{}}}}`)
	if len(k.applied) != 1 {
		t.Fatal("rejected state was applied")
	}

	again := &daemon{k: &fakeKernel{}, caps: d.caps, path: d.path, logf: t.Logf}
	again.load()
	if len(again.state.UIDs) != 1 || again.state.UIDs[10123].Route != "pl" {
		t.Fatalf("reloaded %+v", again.state)
	}
	if rs := again.k.(*fakeKernel).applied; len(rs) != 1 || rs[0].Text() != k.applied[0].Text() {
		t.Fatal("reload applied different rules")
	}
}

func TestLoadFinishesAChange(t *testing.T) {
	d, k := newDaemon(t)
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	k.socks = []sock{{uid: 10123, proto: tcp, local: netip.MustParseAddrPort("10.0.0.2:40000"), remote: netip.MustParseAddrPort("192.0.2.1:443")}}
	again := func() *fakeKernel {
		k := &fakeKernel{socks: k.socks}
		(&daemon{k: k, caps: d.caps, path: d.path, logf: t.Logf}).load()
		return k
	}
	if k := again(); len(k.applied) != 1 || len(k.killed) != 0 {
		t.Errorf("after a change that was done: applied %d times, closed %v", len(k.applied), k.killed)
	}
	if err := d.save(State{}); err != nil {
		t.Fatal(err)
	}
	if k := again(); len(k.applied) != 2 || len(k.killed) != 1 {
		t.Errorf("after a change that was not: applied %d times, closed %v", len(k.applied), k.killed)
	}
	if k := again(); len(k.applied) != 1 || len(k.killed) != 0 {
		t.Errorf("once more: applied %d times, closed %v", len(k.applied), k.killed)
	}
	if err := os.WriteFile(d.appliedPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if k := again(); len(k.applied) != 1 || len(k.killed) != 0 {
		t.Errorf("without a record: applied %d times, closed %v", len(k.applied), k.killed)
	}
}

func TestLoadCorruptState(t *testing.T) {
	d, k := newDaemon(t)
	if err := os.WriteFile(d.path, []byte(`{"uids":{"0":{"route":"x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.load()
	if len(d.state.UIDs) != 0 || len(k.applied) != 1 || !k.applied[0].empty() {
		t.Fatal("corrupt state was applied")
	}
}

func TestApplyFailureReported(t *testing.T) {
	d, k := newDaemon(t)
	k.fail = errors.New("nft_tproxy missing")
	r := call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	var st status
	if err := json.Unmarshal(r.Result.(json.RawMessage), &st); err != nil {
		t.Fatal(err)
	}
	if !r.OK || st.Applied || st.Error == "" || st.UIDs != 1 {
		t.Fatalf("status %+v", st)
	}
}

func TestReconcileRestores(t *testing.T) {
	d, k := newDaemon(t)
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	k.broken = true
	d.reconcile()
	if len(k.applied) != 2 || k.applied[1].Text() != k.applied[0].Text() {
		t.Fatal("reconcile did not restore the same rules")
	}
}

func TestServeLines(t *testing.T) {
	d, _ := newDaemon(t)
	in := strings.NewReader("{\"id\":1,\"method\":\"ping\"}\n\n{\"id\":2,\"method\":\"state\"}\n")
	var out bytes.Buffer
	d.serve(struct {
		io.Reader
		io.Writer
	}{in, &out})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"id":1`) || !strings.Contains(lines[1], `"id":2`) {
		t.Fatalf("replies %q", lines)
	}
}

func FuzzHandle(f *testing.F) {
	f.Add(`{"id":1,"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"uids":{"10123":{"route":"pl"}}}}`)
	f.Add(`{"method":"flushDns","params":{"netIds":[1]}}`)
	f.Add(`{"method":"rules","params":null}`)
	f.Fuzz(func(t *testing.T, line string) {
		d := &daemon{k: &fakeKernel{}, caps: Caps{Redirect: true, TProxy: true, IPv6: true}, path: filepath.Join(t.TempDir(), "s"), logf: func(string, ...any) {}}
		out := d.handle([]byte(line))
		if !json.Valid(bytes.TrimSpace(out)) {
			t.Fatalf("invalid reply %q", out)
		}
		for u := range d.state.UIDs {
			if u < firstAppUID {
				t.Fatalf("uid %d steered", u)
			}
		}
	})
}

func TestReconcileRetriesFailedApply(t *testing.T) {
	d, k := newDaemon(t)
	var logged []string
	d.logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	k.fail = errors.New("busy")
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	k.socks = []sock{{uid: 10123, proto: tcp, local: netip.MustParseAddrPort("192.0.2.1:40000"), remote: netip.MustParseAddrPort("198.51.100.2:443")}}
	d.reconcile()
	if len(k.applied) != 2 || d.status().Applied || len(k.killed) != 0 {
		t.Fatalf("%d applies, %+v, %d connections closed while the kernel refuses", len(k.applied), d.status(), len(k.killed))
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "busy") {
		t.Fatalf("a refusal that repeats is logged as %q, want it once", logged)
	}
	k.fail = nil
	d.reconcile()
	if st := d.status(); len(k.applied) != 3 || !st.Applied || st.Error != "" || len(k.killed) != 1 {
		t.Fatalf("%d applies, %+v, %d connections closed after the kernel took the rules", len(k.applied), st, len(k.killed))
	}
	d.reconcile()
	if len(k.applied) != 3 {
		t.Fatal("applied again without a failure")
	}
}

func TestReconcileRetriesFailedLoad(t *testing.T) {
	d, k := newDaemon(t)
	if err := os.WriteFile(d.path, []byte(`{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	k.fail = errors.New("busy")
	d.load()
	k.fail = nil
	d.reconcile()
	if len(k.applied) != 2 || !k.applied[1].routed() || !d.status().Applied {
		t.Fatalf("%d applies, %+v", len(k.applied), d.status())
	}
}

func TestReconcileReportsFailedRepair(t *testing.T) {
	d, k := newDaemon(t)
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	k.broken, k.fail = true, errors.New("busy")
	d.reconcile()
	if d.status().Applied {
		t.Fatal("missing rules are reported as applied")
	}
	k.fail = nil
	d.reconcile()
	if !d.status().Applied {
		t.Fatalf("%+v", d.status())
	}
}

func TestReconcileSkipsDestroyAtSteadyState(t *testing.T) {
	d, k := newDaemon(t)
	k.socks = []sock{{uid: 10123, proto: tcp, local: netip.MustParseAddrPort("192.0.2.1:40000"), remote: netip.MustParseAddrPort("198.51.100.2:443")}}

	for range 5 {
		d.reconcile()
	}
	if k.destroys != 0 {
		t.Fatalf("idle daemon without routes called destroy %d times", k.destroys)
	}

	routePL := `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102},{"id":"de","tcp":7103}],"uids":{"10123":{"route":"pl"}}}}`
	if r := call(t, d, routePL); !r.OK {
		t.Fatalf("apply pl: %+v", r)
	}
	if k.destroys != 1 || len(k.killed) != 1 {
		t.Fatalf("destroys=%d killed=%d, want 1 and 1", k.destroys, len(k.killed))
	}

	for range 5 {
		d.reconcile()
	}
	k.broken = true
	d.reconcile()
	call(t, d, routePL)
	if k.destroys != 1 {
		t.Fatalf("steady-state reconcile/repair/re-apply called destroy %d times, want 1", k.destroys)
	}

	routeDE := `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102},{"id":"de","tcp":7103}],"uids":{"10123":{"route":"de"}}}}`
	k.fail = errors.New("busy")
	call(t, d, routeDE)
	d.reconcile()
	if k.destroys != 1 || len(k.killed) != 1 {
		t.Fatalf("failed apply/reconcile called destroy: destroys=%d killed=%d", k.destroys, len(k.killed))
	}

	k.fail = nil
	d.reconcile()
	if k.destroys != 2 || len(k.killed) != 2 {
		t.Fatalf("delayed apply retry destroys=%d killed=%d, want 2 and 2", k.destroys, len(k.killed))
	}
	for range 3 {
		d.reconcile()
	}
	if k.destroys != 2 {
		t.Fatalf("steady-state after retry destroys=%d, want 2", k.destroys)
	}
}

func TestEveryPartOfTheStateClosesMovedConnections(t *testing.T) {
	changed := map[string]State{
		"Routes":  {Routes: []Route{{ID: "pl", TCP: 7102}}},
		"Mitm":    {Mitm: &Mitm{TCP: 7200}},
		"DNS":     {DNS: &DNS{}},
		"Default": {Default: &Default{}},
		"UIDs":    {UIDs: map[uint32]Choice{10123: {Route: "pl"}}},
		"Senders": {Senders: []uint32{10123}},
	}
	for i := range reflect.TypeFor[State]().NumField() {
		if !reflect.TypeFor[State]().Field(i).IsExported() {
			continue
		}
		name := reflect.TypeFor[State]().Field(i).Name
		next, ok := changed[name]
		if !ok {
			t.Fatalf("no change of %s to try", name)
		}
		d, k := newDaemon(t)
		d.applied, d.state = State{}, next
		d.closeMoved()
		if k.destroys != 1 {
			t.Errorf("a change of %s looks at no connections", name)
		}
	}
}

func TestRouteNumbersOutliveARestart(t *testing.T) {
	d := &daemon{k: &fakeKernel{}, path: filepath.Join(t.TempDir(), "state.json"), logf: t.Logf}
	apply := func(routes string) {
		if r := d.handle([]byte(`{"method":"apply","params":{"routes":[` + routes + `]}}`)); !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("%s", r)
		}
	}
	apply(`{"id":"a","tcp":7101},{"id":"b","tcp":7102}`)
	apply(`{"id":"b","tcp":7102},{"id":"c","tcp":7103}`)
	want := d.state.Routes
	d.state = State{}
	d.load()
	if !slices.Equal(d.state.Routes, want) || want[0].number != 2 {
		t.Errorf("after a restart %+v, before %+v", d.state.Routes, want)
	}
	if err := os.WriteFile(d.numbersPath(), []byte(`{"b":99,"c":-1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d.load()
	if d.state.Routes[0].number != 1 || d.state.Routes[1].number != 2 {
		t.Errorf("with a broken file: %+v", d.state.Routes)
	}
}

func TestRouteEndStaysHeldWhenDestroyFails(t *testing.T) {
	d, k := newDaemon(t)
	call(t, d, `{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`)
	before, err := os.ReadFile(d.appliedPath())
	if err != nil {
		t.Fatal(err)
	}
	k.socks = []sock{{uid: 10123, proto: tcp, remote: netip.MustParseAddrPort("192.0.2.9:22")}}
	k.applied, k.killed = nil, nil
	k.destroyErr = errors.New("netlink busy")

	r := call(t, d, `{"method":"apply","params":{}}`)
	var st status
	if err := json.Unmarshal(r.Result.(json.RawMessage), &st); err != nil {
		t.Fatal(err)
	}
	if !r.OK || st.Applied || !strings.Contains(st.Error, "netlink busy") {
		t.Fatalf("status after destroy failure: ok=%t %+v", r.OK, st)
	}
	if len(k.applied) != 1 || !strings.Contains(k.applied[0].Text(), "10123 : goto "+closedAll) {
		t.Fatalf("expected leaving reject ruleset only, got %d applies", len(k.applied))
	}
	if len(k.killed) != 0 || !d.applied.routed() {
		t.Fatalf("advanced state on destroy failure: killed=%d applied.routed=%t", len(k.killed), d.applied.routed())
	}
	afterFail, err := os.ReadFile(d.appliedPath())
	if err != nil || !bytes.Equal(before, afterFail) {
		t.Fatalf("applied.json changed on destroy failure: %v %s", err, afterFail)
	}

	d.reconcile()
	if d.status().Applied || len(k.applied) != 2 || !strings.Contains(k.applied[1].Text(), "10123 : goto "+closedAll) {
		t.Fatalf("reconcile opened direct while destroy still fails: %+v applies=%d", d.status(), len(k.applied))
	}

	k.destroyErr = nil
	k.closing = func() {
		k.closing = nil
		k.fail = errors.New("transient")
	}
	d.reconcile()
	if d.status().Applied || len(k.killed) != 1 || !d.applied.routed() {
		t.Fatalf("advanced state when final apply failed: %+v killed=%d applied.routed=%t", d.status(), len(k.killed), d.applied.routed())
	}
	afterStep2Fail, err := os.ReadFile(d.appliedPath())
	if err != nil || !bytes.Equal(before, afterStep2Fail) {
		t.Fatalf("applied.json changed when final apply failed: %v %s", err, afterStep2Fail)
	}

	k.fail = nil
	k.socks = nil
	d.reconcile()
	if st := d.status(); !st.Applied || st.Error != "" || d.applied.routed() {
		t.Fatalf("reconcile did not finish route end: %+v applied.routed=%t", st, d.applied.routed())
	}
	if !k.applied[len(k.applied)-1].empty() {
		t.Fatalf("last applied ruleset is not empty")
	}
	final, err := os.ReadFile(d.appliedPath())
	if err != nil || bytes.Equal(before, final) {
		t.Fatalf("applied.json not updated after success: %v %s", err, final)
	}
}
