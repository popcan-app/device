//go:build it && linux

package main

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func farLookup(t *testing.T, uid int) bool {
	t.Helper()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := unix.Fchown(fd, uid, -1); err != nil {
		t.Fatal(err)
	}
	if err := unix.Connect(fd, &unix.SockaddrInet4{Port: 53, Addr: [4]byte{198, 51, 100, 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := unix.Write(fd, []byte("hi")); err != nil {
		return false
	}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 500000})
	_, err = read(fd, make([]byte, 16))
	return err == nil
}

func TestKernelClones(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	caps := probe()
	if !caps.DNS || !caps.TProxy {
		t.Fatalf("available %+v", caps)
	}
	d := &daemon{k: linuxKernel{}, caps: caps, path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	udpPL, tcpPL, steered := tproxyOne(t, 7222), acceptOne(t, 7102), udpOne(t, 7053)
	far, farDNS := farAddr+":7000", farAddr+":53"
	const routed, direct, exempt, unknown = 1010123, 1110123, 1110124, 1210123
	for _, tt := range []struct {
		name, state   string
		dns, unlisted bool
	}{
		{"no default", fmt.Sprintf(`"uids":{"%d":{"route":"pl"}}`, routed), false, true},
		{"dns listener", fmt.Sprintf(`"dns":{"port":7053},"default":{"dns":true},"uids":{"10123":{"route":"pl"},"%d":{"route":"pl"},"%d":{"dns":true},"%d":{}}`, routed, direct, exempt), true, false},
		{"default route", fmt.Sprintf(`"default":{"route":"pl"},"uids":{"%d":{"route":"pl"},"%d":{},"%d":{}}`, routed, direct, exempt), false, false},
		{"reject", fmt.Sprintf(`"default":{"reject":true},"uids":{"%d":{"route":"pl"},"%d":{},"%d":{}}`, routed, direct, exempt), false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222}],` + tt.state + `}}`))
			if !strings.Contains(string(r), `"applied":true`) {
				t.Fatalf("apply: %s", r)
			}
			if farLookup(t, routed) {
				t.Error("a lookup of the routed clone went out directly")
			}
			expect(t, udpPL, farDNS)
			runAs(t, bin, routed, "udp", farDNS)
			expect(t, udpPL, farDNS)
			if out := runAs(t, bin, routed, "tcp", far); out != "ok" {
				t.Errorf("tcp of the routed clone: %s", out)
			}
			expect(t, tcpPL, far)
			if out := runAs(t, bin, routed, "ping", farAddr); out == "ok" {
				t.Error("ping of the routed clone left the device")
			}

			if got := farLookup(t, direct); got == tt.dns {
				t.Errorf("a lookup of the direct clone reached the network: %t", got)
			}
			if tt.dns {
				expect(t, steered, "")
			}
			if !farLookup(t, exempt) {
				t.Error("no answer to a lookup of the direct clone without dns steering")
			}
			for _, mode := range []string{"tcp", "udp"} {
				if out := runAs(t, bin, direct, mode, far); out != "ok" {
					t.Errorf("%s of the direct clone: %s", mode, out)
				}
			}

			if got := farLookup(t, unknown); got != tt.unlisted {
				t.Errorf("a lookup of a clone nobody listed reached the network: %t", got)
			}
			if out := runAs(t, bin, unknown, "tcp", far); (out == "ok") != tt.unlisted {
				t.Errorf("tcp of a clone nobody listed: %s", out)
			}
			for _, uid := range []int{1099001, 1199001, 100000123} {
				if farLookup(t, uid) {
					t.Errorf("a lookup of uid %d reached the network", uid)
				}
			}
			expectNone(t, udpPL, "a clone that is not on the route")
			expectNone(t, steered, "a clone that is not covered")
		})
	}
}

func TestKernelUnlistedClones(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	d := &daemon{k: linuxKernel{}, caps: probe(), path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	steered := udpOne(t, 7053)
	const listed, unknown, isolated = 1110123, 1210123, 1099001
	for _, tt := range []struct {
		name, state string
		dns, tcp    bool
	}{
		{"dns listener", `"dns":{"port":7053},"default":{"dns":true}`, true, true},
		{"default mitm", `"mitm":{"tcp":7300},"default":{"mitm":true}`, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := d.handle([]byte(fmt.Sprintf(`{"method":"apply","params":{%s,"uids":{"%d":{}}}}`, tt.state, listed)))
			if !strings.Contains(string(r), `"applied":true`) {
				t.Fatalf("apply: %s", r)
			}
			if farLookup(t, unknown) {
				t.Error("a lookup of a clone nobody listed reached the network")
			}
			if tt.dns {
				expect(t, steered, "")
			}
			if out := runAs(t, bin, unknown, "tcp", farAddr+":7000"); (out == "ok") != tt.tcp {
				t.Errorf("tcp of a clone nobody listed: %s", out)
			}
			for _, uid := range []int{listed, isolated} {
				if !farLookup(t, uid) {
					t.Errorf("no answer to a lookup of uid %d", uid)
				}
				if out := runAs(t, bin, uint32(uid), "tcp", farAddr+":7000"); out != "ok" {
					t.Errorf("tcp of uid %d: %s", uid, out)
				}
			}
			expectNone(t, steered, "a clone that is not covered")
		})
	}
}

func TestKernelServicesThatSendForApps(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	d := &daemon{k: linuxKernel{}, caps: probe(), path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	const routed, direct, unknown = 10123, 10026, 10777
	for _, tt := range []struct {
		name, state             string
		routed, unknown, player bool
	}{
		{"nothing steered", `"uids":{}`, true, true, true},
		{"a route", `"uids":{"10123":{"route":"pl"},"10026":{}}`, false, true, false},
		{"a default route", `"default":{"route":"pl"},"uids":{"10123":{"route":"pl"},"10026":{}}`, false, false, false},
		{"reject", `"default":{"reject":true},"uids":{"10123":{"route":"pl"},"10026":{}}`, false, false, false},
		{"reject without a route", `"default":{"reject":true},"uids":{"10123":{},"10026":{}}`, true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222}],` + tt.state + `}}`))
			if !strings.Contains(string(r), `"applied":true`) {
				t.Fatalf("apply: %s", r)
			}
			for uid, want := range map[int]bool{routed: tt.routed, direct: true, unknown: tt.unknown, aidSystem: true} {
				if got := answered(t, aidSystem, uid, farAddr+":7000"); got != want {
					t.Errorf("a socket the system opened for uid %d: answered %t", uid, got)
				}
			}
			for _, mode := range []string{"tcp", "udp"} {
				if out := runAs(t, bin, aidMedia, mode, farAddr+":7000"); (out == "ok") != tt.player {
					t.Errorf("%s of the media server: %s", mode, out)
				}
			}
			if got := farLookup(t, aidMedia); got != tt.player {
				t.Errorf("a lookup of the media server: answered %t", got)
			}
		})
	}
}

func TestKernelSendersForApps(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	d := &daemon{k: linuxKernel{}, caps: probe(), path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	udpPL, tcpPL, steered := tproxyOne(t, 7222), acceptOne(t, 7102), udpOne(t, 7053)
	acceptOne(t, 7300)
	const sender, other, far = 10023, 10026, farAddr + ":7000"
	for _, tt := range []struct {
		name, state string
		tcp, udp    bool
		lookup      bool
		onRoute     bool
	}{
		{"nothing steered", `"uids":{}`, true, true, true, false},
		{"only dns", `"dns":{"port":7053},"default":{"dns":true},"uids":{"10023":{"dns":true},"10026":{}}`, true, true, false, false},
		{"an app on a route", `"uids":{"10123":{"route":"pl"}}`, false, false, false, false},
		{"an app of a clone on a route", `"uids":{"1010123":{"route":"pl"}}`, false, false, false, false},
		{"with a dns listener and mitm", `"mitm":{"tcp":7300,"ports":[7000]},"dns":{"port":7053},"default":{"dns":true},"uids":{"10023":{"mitm":true,"dns":true},"10026":{},"10123":{"route":"pl"}}`, false, false, false, false},
		{"reject", `"default":{"reject":true},"uids":{"10023":{},"10026":{}}`, false, false, false, false},
		{"on a route itself", `"uids":{"10023":{"route":"pl"},"10123":{"route":"pl"}}`, true, true, false, true},
		{"on the default route", `"default":{"route":"pl"},"uids":{"10026":{}}`, true, true, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222}],"senders":[10023],` + tt.state + `}}`))
			if !strings.Contains(string(r), `"applied":true`) {
				t.Fatalf("apply: %s", r)
			}
			held := !tt.tcp
			if strings.Contains(string(r), `"held":[10023]`) != held {
				t.Errorf("status: %s", r)
			}
			if out := runAs(t, bin, sender, "tcp", far); (out == "ok") != tt.tcp {
				t.Errorf("tcp of the sender: %s", out)
			}
			if tt.onRoute {
				expect(t, tcpPL, far)
				runAs(t, bin, sender, "udp", far)
				expect(t, udpPL, far)
			} else if out := runAs(t, bin, sender, "udp", far); (out == "ok") != tt.udp {
				t.Errorf("udp of the sender: %s", out)
			}
			if got := farLookup(t, sender); got != tt.lookup {
				t.Errorf("a lookup of the sender: answered %t", got)
			}
			if tt.onRoute {
				expect(t, udpPL, farAddr+":53")
			}
			if tt.name == "only dns" {
				expect(t, steered, "")
			}
			if held {
				expectNone(t, steered, "a sender that is held")
			}
			for _, mode := range []string{"tcp", "udp"} {
				if out := runAs(t, bin, other, mode, far); out != "ok" {
					t.Errorf("%s of a direct app: %s", mode, out)
				}
			}
			if !farLookup(t, other) {
				t.Error("no answer to a lookup of a direct app")
			}
		})
	}
}

func TestKernelSendersWhileRulesChange(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	tags := fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	const sender, cloneSender, far, far6 = 10023, 1010023, farAddr + ":7000", "[" + farAddr6 + "]:7000"
	path := t.TempDir() + "/state.json"
	d := &daemon{k: linuxKernel{}, caps: probe(), path: path, logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	apply := func(state string) {
		t.Helper()
		r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222}],"senders":[10023,1010023],` + state + `}}`))
		if !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	reach := func(want bool) {
		t.Helper()
		for _, uid := range []uint32{sender, cloneSender} {
			for _, c := range [][2]string{{"tcp", far}, {"tcp", far6}, {"udp", far}, {"udp", far6}, {"ping", farAddr}, {"ping", farAddr6}} {
				if out := runAs(t, bin, uid, c[0], c[1]); (out == "ok") != want {
					t.Errorf("uid %d %s %s: %s, want an answer %t", uid, c[0], c[1], out, want)
				}
			}
		}
	}
	taggedAsDirect := func(owner int) bool {
		t.Helper()
		fd := resolverSocket(t, owner, unix.AF_INET, unix.SOCK_DGRAM, 0)
		defer unix.Close(fd)
		tagAs(t, tags, fd, 10026)
		_, to := sockAddr(farAddr, 53)
		return ask(fd, to) == "network"
	}
	for _, state := range []string{`"uids":{"10123":{"route":"pl"}}`, `"uids":{"1010123":{"route":"pl"}}`, `"default":{"reject":true},"uids":{"10023":{},"1010023":{},"10026":{}}`} {
		apply(`"uids":{}`)
		reach(true)
		held := []*running{startAs(t, bin, sender, "hold", far, 0), startAs(t, bin, cloneSender, "hold", far6, 0)}
		app := startAs(t, bin, 10026, "hold", far, 0)
		for _, c := range append(held, app) {
			c.line(t, "connected")
		}
		apply(state)
		for _, c := range held {
			if got := c.rest(t); got != "cut" {
				t.Errorf("%s: a running download is %s", state, got)
			}
		}
		if got := app.rest(t); got != "alive" {
			t.Errorf("%s: the connection of a direct app is %s", state, got)
		}
		reach(false)
		if taggedAsDirect(sender) {
			t.Errorf("%s: a sender's socket tagged with a direct app got an answer", state)
		}
		if farLookup(t, sender) || farLookup(t, cloneSender) {
			t.Errorf("%s: a lookup made for a sender got an answer", state)
		}
		if !farLookup(t, 10026) {
			t.Errorf("%s: a lookup made for a direct app got no answer", state)
		}

		if err := d.k.apply(Ruleset{}); err != nil {
			t.Fatal(err)
		}
		d = &daemon{k: linuxKernel{}, caps: probe(), path: path, logf: t.Logf}
		d.load()
		reach(false)
	}
	apply(`"uids":{}`)
	reach(true)
}
