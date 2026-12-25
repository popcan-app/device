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
	_, err = unix.Read(fd, make([]byte, 16))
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
