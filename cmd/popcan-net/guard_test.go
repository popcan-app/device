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
	"testing"
)

var testContainer = Container{
	Interfaces: []Iface{
		{Name: "eth0", Prefixes: []string{"172.18.0.5/16", "fd00:18::5/64", "fe80::42:acff:fe12:5/64"}},
		{Name: "eth1", Prefixes: []string{"10.10.0.7/24"}},
	},
	DNS: []string{"172.18.0.1", "192.168.5.3"},
}

func TestGuardGolden(t *testing.T) {
	s := State{Routes: []Route{{ID: "pl", TCP: 7102, UDP: 7202, DNS: 7302}}, Mitm: &Mitm{TCP: 8181, Ports: []int{80, 443}}}
	g, err := buildGuard(testContainer, GuardConfig{Ports: []int{9000, 7102}}, listenerPorts(s))
	if err != nil {
		t.Fatal(err)
	}
	got := g.Text()
	path := filepath.Join("testdata", "guard.nft")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("%s differs; run go test ./cmd/popcan-net -update\n%s", path, got)
	}
}

func TestBuildGuard(t *testing.T) {
	tests := []struct {
		name    string
		c       Container
		cfg     GuardConfig
		s       State
		ports   []int
		nets    []string
		dns     []string
		wantErr bool
	}{
		{name: "nothing configured", ports: []int{5555}, nets: []string{"169.254.0.0/16"}},
		{name: "extra subnets", cfg: GuardConfig{Subnets: []string{"192.168.1.0/24", "2001:db8::/48"}}, ports: []int{5555},
			nets: []string{"169.254.0.0/16", "192.168.1.0/24", "2001:db8::/48"}},
		{name: "listeners and extra ports", cfg: GuardConfig{Ports: []int{9000}}, s: State{Routes: []Route{{ID: "a", TCP: 7000, UDP: 7001}}, Mitm: &Mitm{TCP: 8000}},
			ports: []int{5555, 7000, 7001, 8000, 9000}, nets: []string{"169.254.0.0/16"}},
		{name: "subnets without link-local, resolvers only inside them", c: testContainer, ports: []int{5555},
			nets: []string{"10.10.0.0/24", "169.254.0.0/16", "172.18.0.0/16", "fd00:18::/64"}, dns: []string{"172.18.0.1"}},
		{name: "a link-local resolver stays reachable", c: Container{DNS: []string{"169.254.169.253"}}, ports: []int{5555},
			nets: []string{"169.254.0.0/16"}, dns: []string{"169.254.169.253"}},
		{name: "overlapping prefixes merge", c: Container{Interfaces: []Iface{{Name: "eth0", Prefixes: []string{"10.0.0.1/24", "10.0.0.9/16"}}}},
			ports: []int{5555}, nets: []string{"10.0.0.0/16", "169.254.0.0/16"}},
		{name: "bad interface name", c: Container{Interfaces: []Iface{{Name: "eth0\"; drop"}}}, wantErr: true},
		{name: "lo is not a container interface", c: Container{Interfaces: []Iface{{Name: "lo"}}}, wantErr: true},
		{name: "bad prefix", c: Container{Interfaces: []Iface{{Name: "eth0", Prefixes: []string{"nope"}}}}, wantErr: true},
		{name: "bad resolver", c: Container{DNS: []string{"x"}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, err := buildGuard(tt.c, tt.cfg, listenerPorts(tt.s))
			if tt.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(g.Ports, tt.ports) {
				t.Errorf("ports %v, want %v", g.Ports, tt.ports)
			}
			if nets := append(strs(g.Nets4), strs(g.Nets6)...); !slices.Equal(nets, tt.nets) && (len(nets) > 0 || len(tt.nets) > 0) {
				t.Errorf("nets %v, want %v", nets, tt.nets)
			}
			if dns := append(strs(g.DNS4), strs(g.DNS6)...); !slices.Equal(dns, tt.dns) && (len(dns) > 0 || len(tt.dns) > 0) {
				t.Errorf("dns %v, want %v", dns, tt.dns)
			}
		})
	}
}

func TestGuardConfigSubnets(t *testing.T) {
	tests := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{in: `{"ports":[],"subnets":["192.168.1.7/24","192.168.1.0/24","10.0.0.0/8"]}`, want: []string{"10.0.0.0/8", "192.168.1.0/24"}},
		{in: `{"ports":[]}`},
		{in: `{"ports":[],"subnets":["0.0.0.0/0"]}`, wantErr: true},
		{in: `{"ports":[],"subnets":["::/8"]}`, wantErr: true},
		{in: `{"ports":[],"subnets":["127.0.0.0/8"]}`, wantErr: true},
		{in: `{"ports":[],"subnets":["nope"]}`, wantErr: true},
	}
	for _, tt := range tests {
		c, err := decodeGuardConfig([]byte(tt.in))
		if tt.wantErr != (err != nil) {
			t.Fatalf("%s: err %v", tt.in, err)
		}
		if !tt.wantErr && !slices.Equal(c.Subnets, tt.want) {
			t.Errorf("%s: %v, want %v", tt.in, c.Subnets, tt.want)
		}
	}
}

func TestKeepPorts(t *testing.T) {
	k := keepPorts(nil, []int{7102, 8181})
	k = keepPorts(k, []int{7202})
	if !slices.Equal(k, []int{7102, 8181, 7202}) {
		t.Fatalf("removed listener ports not kept: %v", k)
	}
	for p := 1; p <= maxGuardPorts+10; p++ {
		k = keepPorts(k, []int{20000 + p, 7202})
	}
	if len(k) != maxGuardPorts || !slices.Contains(k, 7202) || slices.Contains(k, 7102) {
		t.Fatalf("cap: %d %v", len(k), k)
	}
}

func TestAppUIDs(t *testing.T) {
	tests := []struct {
		uid  uint32
		want bool
	}{
		{0, false}, {1000, false}, {2000, false}, {9999, false}, {65532, false}, {65534, false},
		{10000, true}, {19999, true}, {20000, true}, {29999, true}, {30000, false}, {89999, false},
		{90000, true}, {99999, true}, {100000, false}, {101000, false},
		{110057, true}, {1010057, true}, {1099001, true}, {25610057, true}, {99929999, true}, {99930000, false},
		{100000000, true}, {2147483647, true}, {0xfffffffe, true},
	}
	for _, tt := range tests {
		if got := isAppUID(tt.uid); got != tt.want {
			t.Errorf("isAppUID(%d) = %t, want %t", tt.uid, got, tt.want)
		}
	}
	rs := appUIDRanges()
	for i := 1; i < len(rs); i++ {
		if rs[i][0] <= rs[i-1][1] {
			t.Fatalf("ranges overlap or are unsorted at %d", i)
		}
	}
}

func TestDecodeGuardConfig(t *testing.T) {
	tests := []struct {
		in      string
		want    []int
		wantErr bool
	}{
		{in: `{"ports":[]}`, want: []int{}},
		{in: `{"ports":[9000,80,9000]}`, want: []int{80, 9000}},
		{in: `{"ports":[0]}`, wantErr: true},
		{in: `{"ports":[65536]}`, wantErr: true},
		{in: `{"ports":[1],"x":1}`, wantErr: true},
		{in: `[]`, wantErr: true},
		{in: `{"ports":[` + strings.Repeat("1,", 64) + `1]}`, wantErr: true},
	}
	for _, tt := range tests {
		c, err := decodeGuardConfig([]byte(tt.in))
		if tt.wantErr != (err != nil) {
			t.Errorf("%s: err %v", tt.in, err)
			continue
		}
		if err == nil && !slices.Equal(c.Ports, tt.want) {
			t.Errorf("%s: ports %v, want %v", tt.in, c.Ports, tt.want)
		}
	}
}

func TestParseResolvConf(t *testing.T) {
	got := parseResolvConf([]byte("# docker\nnameserver 127.0.0.11\nnameserver 172.18.0.1\noptions ndots:0\nnameserver ::ffff:10.0.0.2\nnameserver bogus\n"))
	if want := []string{"172.18.0.1", "10.0.0.2"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

type fakeGuard struct {
	binds   [][]int
	evicted [][]int
	applied []Guard
	present bool
	fail    error
	live    []Iface
	from    []netip.Prefix
	to      []netip.Prefix
}

func (k *fakeGuard) applyGuard(g Guard) error {
	k.applied = append(k.applied, g)
	k.present = k.fail == nil
	return k.fail
}

func (k *fakeGuard) guardPresent() (bool, error) { return k.present, nil }

func TestGuardianFollowsStateAndRestores(t *testing.T) {
	d, _ := newDaemon(t)
	k := &fakeGuard{}
	d.g = &guardian{k: k, path: filepath.Join(t.TempDir(), "guard.json"), container: testContainer, cfg: GuardConfig{Ports: []int{}}, logf: t.Logf}
	d.g.sync(d.state, true)
	if len(k.applied) != 1 || !slices.Equal(k.applied[0].Ports, []int{5555}) {
		t.Fatalf("applied %+v", k.applied)
	}
	d.reconcile()
	if len(k.applied) != 1 {
		t.Fatal("reconcile reapplied an unchanged guard")
	}
	k.present = false
	d.reconcile()
	if len(k.applied) != 2 {
		t.Fatal("reconcile did not restore a missing table")
	}
	r := call(t, d, `{"id":1,"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10057":{"route":"pl"}}}}`)
	if !r.OK {
		t.Fatalf("apply: %+v", r.Error)
	}
	if last := k.applied[len(k.applied)-1]; !slices.Equal(last.Ports, []int{5555, 7102}) {
		t.Fatalf("route listener not protected: %v", last.Ports)
	}
	n := len(k.applied)
	r = call(t, d, `{"id":5,"method":"apply","params":{"routes":[{"id":"no","tcp":7202}],"uids":{"10057":{"route":"no"}}}}`)
	if !r.OK || len(k.applied) != n+1 || !slices.Equal(k.applied[n].Ports, []int{5555, 7102, 7202}) {
		t.Fatalf("new listener not guarded before steering, or removed one dropped: %+v", k.applied[n:])
	}
	if last := len(k.binds) - 1; len(k.binds) != 3 || !slices.Equal(k.binds[last], []int{5555, 7102, 7202}) || !slices.Equal(k.evicted[last], k.binds[last]) {
		t.Fatalf("binds refused %v, evicted %v", k.binds, k.evicted)
	}
	r = call(t, d, `{"id":2,"method":"guard.set","params":{"ports":[9000]}}`)
	if !r.OK {
		t.Fatalf("guard.set: %+v", r.Error)
	}
	var st guardStatus
	if err := json.Unmarshal(r.Result.(json.RawMessage), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Applied || !slices.Equal(st.Ports, []int{5555, 7102, 7202, 9000}) || !slices.Equal(st.ExtraPorts, []int{9000}) || !slices.Equal(st.Interfaces, []string{"eth0", "eth1"}) {
		t.Fatalf("status %+v", st)
	}
	cfg, err := loadGuardConfig(d.g.path)
	if err != nil || !slices.Equal(cfg.Ports, []int{9000}) {
		t.Fatalf("persisted %+v, %v", cfg, err)
	}
	if r := call(t, d, `{"id":3,"method":"guard.set","params":{"ports":[0]}}`); r.OK || r.Error.Code != "bad_params" {
		t.Fatalf("bad port accepted: %+v", r)
	}
	k.fail = errors.New("no fib")
	d.g.sync(d.state, true)
	if r := call(t, d, `{"id":4,"method":"guard"}`); !r.OK || !strings.Contains(string(r.Result.(json.RawMessage)), `"applied":false`) {
		t.Fatalf("failure not reported: %+v", r)
	}
}

func FuzzDecodeContainer(f *testing.F) {
	b, _ := json.Marshal(testContainer)
	f.Add(b)
	f.Add([]byte(`{"interfaces":[{"name":"eth0","prefixes":["::/0"]}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := decodeContainer(b)
		if err != nil {
			return
		}
		g, err := buildGuard(c, GuardConfig{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(g.Text(), "table inet popcan_guard") {
			t.Fatal("no table")
		}
	})
}

func (k *fakeGuard) interfaces() ([]Iface, error) { return k.live, nil }

func (k *fakeGuard) routeMain(from, to []netip.Prefix) error {
	k.from, k.to = from, to
	return nil
}

func TestMergeContainer(t *testing.T) {
	boot := Container{Interfaces: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24"}}}, DNS: []string{"10.78.0.1"}}
	tests := []struct {
		name string
		live []Iface
		want []Iface
	}{
		{name: "unchanged", live: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.10/24"}}},
			want: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24"}}}},
		{name: "runtime interface added later", live: []Iface{{Name: "eth0"}, {Name: "eth1", Prefixes: []string{"10.77.0.10/24", "fd77::10/64"}}},
			want: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24"}}, {Name: "eth1", Prefixes: []string{"10.77.0.0/24", "fd77::/64"}}}},
		{name: "new address on a known interface", live: []Iface{{Name: "eth0", Prefixes: []string{"10.79.0.4/16"}}},
			want: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24", "10.79.0.0/16"}}}},
		{name: "image and app interfaces ignored", live: []Iface{{Name: "wifiup", Prefixes: []string{"10.254.0.1/30"}}, {Name: "uplink0"}, {Name: "wlan0", Prefixes: []string{"192.168.77.20/24"}}, {Name: "tun0", Prefixes: []string{"10.8.0.2/24"}}, {Name: "ethx"}, {Name: "eth"}},
			want: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24"}}}},
		{name: "disconnected interface stays guarded", live: nil,
			want: []Iface{{Name: "eth0", Prefixes: []string{"10.78.0.0/24"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := mergeContainer(boot, tt.live)
			if !slices.EqualFunc(got.Interfaces, tt.want, func(a, b Iface) bool { return a.Name == b.Name && slices.Equal(a.Prefixes, b.Prefixes) }) {
				t.Fatalf("got %+v, want %+v", got.Interfaces, tt.want)
			}
			if !slices.Equal(got.DNS, boot.DNS) {
				t.Fatalf("dns %v", got.DNS)
			}
		})
	}
	many := boot
	for i := range maxGuardIfaces + 4 {
		many = mergeContainer(many, []Iface{{Name: "eth" + strconv.Itoa(i+1), Prefixes: []string{"10.1." + strconv.Itoa(i) + ".2/24"}}})
	}
	if len(many.Interfaces) != maxGuardIfaces {
		t.Fatalf("%d interfaces", len(many.Interfaces))
	}
	if _, err := buildGuard(many, GuardConfig{}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestMainRules(t *testing.T) {
	c := Container{Interfaces: []Iface{{Name: "eth0"}, {Name: "eth1"}}}
	live := []Iface{
		{Name: "eth0", Prefixes: []string{"10.78.0.10/24", "fe80::1/64"}},
		{Name: "eth1", Prefixes: []string{"10.77.0.10/24", "fd77::10/64"}},
		{Name: "wlan0", Prefixes: []string{"192.168.77.20/24"}},
	}
	from, to := mainRules(c, live)
	if want := []string{"10.77.0.10/32", "10.78.0.10/32", "fd77::10/128"}; !slices.Equal(strs(from), want) {
		t.Fatalf("from %v", from)
	}
	if want := []string{"10.77.0.0/24", "10.78.0.0/24", "fd77::/64"}; !slices.Equal(strs(to), want) {
		t.Fatalf("to %v", to)
	}
}

func TestGuardianGuardsLaterInterfaces(t *testing.T) {
	d, _ := newDaemon(t)
	k := &fakeGuard{live: []Iface{{Name: "eth0", Prefixes: []string{"172.18.0.5/16"}}}}
	d.g = &guardian{k: k, path: filepath.Join(t.TempDir(), "guard.json"), container: Container{Interfaces: []Iface{{Name: "eth0", Prefixes: []string{"172.18.0.0/16"}}}}, cfg: GuardConfig{Ports: []int{}}, logf: t.Logf}
	d.reconcile()
	if len(k.applied) != 1 || !slices.Equal(k.applied[0].Interfaces, []string{"eth0"}) || !slices.Equal(strs(k.to), []string{"172.18.0.0/16"}) {
		t.Fatalf("applied %+v, to %v", k.applied, k.to)
	}
	k.live = append(k.live, Iface{Name: "eth1", Prefixes: []string{"10.77.0.10/24"}}, Iface{Name: "uplink0"})
	d.reconcile()
	last := k.applied[len(k.applied)-1]
	if len(k.applied) != 2 || !slices.Equal(last.Interfaces, []string{"eth0", "eth1"}) || !slices.Contains(last.Nets4, netip.MustParsePrefix("10.77.0.0/24")) {
		t.Fatalf("eth1 not guarded: %+v", k.applied)
	}
	if !slices.Equal(strs(k.from), []string{"10.77.0.10/32", "172.18.0.5/32"}) {
		t.Fatalf("from %v", k.from)
	}
}

func (k *fakeGuard) refuseBinds(ports []int) error {
	k.binds = append(k.binds, ports)
	return nil
}

func (k *fakeGuard) evict(ports []int) error {
	k.evicted = append(k.evicted, ports)
	return nil
}
