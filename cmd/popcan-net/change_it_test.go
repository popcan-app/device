//go:build it && linux

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/unix"
)

type leftPacket struct {
	proto byte
	sport int
	flags byte
	size  int
}

func (p leftPacket) String() string {
	return fmt.Sprintf("protocol %d from port %d, flags %#02x, %d bytes", p.proto, p.sport, p.flags, p.size)
}

func sniff(t *testing.T) func() []leftPacket {
	t.Helper()
	ifi, err := net.InterfaceByName("far0")
	if err != nil {
		t.Fatal(err)
	}
	all := binary.NativeEndian.Uint16(binary.BigEndian.AppendUint16(nil, unix.ETH_P_ALL))
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM, int(all))
	if err != nil {
		t.Fatal(err)
	}
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, 64<<20)
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 200000})
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: all, Ifindex: ifi.Index}); err != nil {
		t.Fatal(err)
	}
	var out []leftPacket
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		b := make([]byte, 2048)
		for {
			n, from, err := unix.Recvfrom(fd, b, 0)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				if stop.Load() {
					return
				}
				continue
			}
			if ll, ok := from.(*unix.SockaddrLinklayer); !ok || ll.Pkttype != unix.PACKET_OUTGOING || n < 24 {
				continue
			}
			var p leftPacket
			var body []byte
			if b[0]>>4 == 4 {
				p.proto, body = b[9], b[int(b[0]&15)*4:n]
			} else if b[0]>>4 == 6 && n >= 44 {
				p.proto, body = b[6], b[40:n]
			} else {
				continue
			}
			p.size = len(body)
			if p.proto == tcp || p.proto == udp {
				p.sport = int(binary.BigEndian.Uint16(body))
			}
			if p.proto == tcp {
				p.flags = body[13]
			}
			if p.proto == icm6 && body[0] != 128 || p.proto == 0 {
				continue
			}
			out = append(out, p)
		}
	}()
	return func() []leftPacket {
		stop.Store(true)
		<-done
		unix.Close(fd)
		return out
	}
}

func socketAs(t *testing.T, uid, fam, typ, proto int) int {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := unix.Setfsuid(uid); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Socket(fam, typ, proto)
	if back := unix.Setfsuid(0); back != nil {
		t.Fatal(back)
	}
	if err != nil {
		t.Fatal(err)
	}
	return fd
}

func TestKernelRouteEnds(t *testing.T) {
	d, _ := sharedPorts(t)
	apply := func(params string) {
		t.Helper()
		if r := d.handle([]byte(`{"method":"apply","params":` + params + `}`)); !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	const routes = `"routes":[{"id":"pl","tcp":7102,"udp":7222}],"mitm":{"tcp":7102,"ports":[7000]},"dns":{"port":7053}`
	port := 41000
	for _, was := range []string{`{"route":"pl"}`, `{"mitm":true}`, `{"route":"pl","mitm":true}`} {
		for _, then := range []string{`{}`, `{` + routes + `,"uids":{"10130":{"dns":true}}}`, `{` + routes + `,"uids":{"10140":{"route":"pl"}}}`} {
			for _, ip := range []string{farAddr, farAddr6} {
				port++
				t.Run(was+" "+then+" "+ip, func(t *testing.T) {
					apply(`{` + routes + `,"uids":{"10123":` + was + `}}`)
					fam, to := sockAddr(ip, 7000)
					fd := socketAs(t, 10123, fam, unix.SOCK_STREAM, 0)
					defer unix.Close(fd)
					_, local := sockAddr(map[int]string{unix.AF_INET: "0.0.0.0", unix.AF_INET6: "::"}[fam], port)
					if err := unix.Bind(fd, local); err != nil {
						t.Fatal(err)
					}
					if err := connect(fd, to); err != nil {
						t.Fatal(err)
					}
					left := sniff(t)
					apply(then)
					_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1})
					_, werr := unix.Write(fd, []byte("secret"))
					b := make([]byte, 16)
					n, rerr := read(fd, b)
					t.Logf("write %v, read %q %v", werr, b[:max(n, 0)], rerr)
					for _, p := range left() {
						if p.sport == port {
							t.Errorf("left: %v", p)
						}
					}
				})
			}
		}
	}
}

func flood(t *testing.T, uid int, typ, proto int, ip string, port int, data []byte, stop *atomic.Bool) *sync.WaitGroup {
	var wg sync.WaitGroup
	for range 3 {
		fam, to := sockAddr(ip, port)
		fd := socketAs(t, uid, fam, typ, proto)
		wg.Go(func() {
			defer unix.Close(fd)
			for !stop.Load() {
				_ = unix.Sendto(fd, data, unix.MSG_DONTWAIT, to)
			}
		})
	}
	return &wg
}

func changing(t *testing.T, caps Caps, n int) {
	for i := range n {
		s, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303}],"uids":{"` + strconv.Itoa(10140+i%2) + `":{"route":"de"},"10123":{"route":"pl"},"10124":{"route":"de"}}}`))
		if err == nil {
			err = linuxKernel{}.apply(compile(s, caps))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestKernelPingsWhileRulesChange(t *testing.T) {
	d, _ := sharedPorts(t)
	for _, dns := range []bool{true, false} {
		t.Run(fmt.Sprintf("dns %t", dns), func(t *testing.T) {
			caps := d.caps
			caps.DNS, caps.Owners = dns, dns
			changing(t, caps, 1)
			left := sniff(t)
			var stop atomic.Bool
			wg := flood(t, 10124, unix.SOCK_DGRAM, unix.IPPROTO_ICMP, farAddr, 0, []byte{8, 0, 0, 0, 0, 0, 0, 1, 'h', 'i'}, &stop)
			wg2 := flood(t, 10124, unix.SOCK_DGRAM, 0, farAddr, 7000, []byte("hi"), &stop)
			changing(t, caps, 300)
			stop.Store(true)
			wg.Wait()
			wg2.Wait()
			got := left()
			t.Logf("%d left", len(got))
			if len(got) > 0 {
				t.Errorf("%v", got[0])
			}
		})
	}
}

func TestKernelGuardChanges(t *testing.T) {
	farNet(t, copyExecutable(t))
	g, err := buildGuard(Container{Interfaces: []Iface{{Name: "far0", Prefixes: []string{"198.51.100.1/24"}}}}, GuardConfig{Ports: []int{9000}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("nft", "delete", "table", "inet", guardTableName).Run() })
	if err := applyGuardTable(g); err != nil {
		t.Fatal(err)
	}
	left := sniff(t)
	var stop atomic.Bool
	wg := flood(t, 10124, unix.SOCK_DGRAM, 0, farAddr, 7000, []byte("hi"), &stop)
	for range 300 {
		if err := applyGuardTable(g); err != nil {
			t.Fatal(err)
		}
		if present, err := (linuxGuard{}).guardPresent(); err != nil || !present {
			t.Fatalf("present %t %v", present, err)
		}
	}
	stop.Store(true)
	wg.Wait()
	got := left()
	t.Logf("%d left", len(got))
	if len(got) > 0 {
		t.Errorf("%v", got[0])
	}
}

func TestKernelRouteOrderChanges(t *testing.T) {
	d, _ := sharedPorts(t)
	answeringTProxy(t, "aa", 7221)
	change := func(i int) {
		a := []string{`{"id":"aa","tcp":7104,"udp":7221},{"id":"pl","tcp":7102,"udp":7222}`, `{"id":"pl","tcp":7102,"udp":7222},{"id":"aa","tcp":7104,"udp":7221}`}[i%2]
		if r := d.handle([]byte(`{"method":"apply","params":{"routes":[` + a + `],"uids":{"10123":{"route":"pl"},"10124":{"route":"aa"}}}}`)); !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	change(0)
	var sent, wrong atomic.Int64
	var stop atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		fam, to := sockAddr(farAddr, 7000)
		fd := socketAs(t, 10123, fam, unix.SOCK_DGRAM, 0)
		wg.Go(func() {
			defer unix.Close(fd)
			b := make([]byte, 64)
			for !stop.Load() {
				_ = unix.Sendto(fd, []byte("network"), 0, to)
				sent.Add(1)
				for {
					n, _, err := unix.Recvfrom(fd, b, unix.MSG_DONTWAIT)
					if err != nil {
						break
					}
					if string(b[:n]) != "pl" {
						wrong.Add(1)
					}
				}
			}
		})
	}
	for i := range 300 {
		change(i + 1)
	}
	for range 150 {
		change(1)
		d.load()
		change(0)
		d.load()
	}
	stop.Store(true)
	wg.Wait()
	t.Logf("%d sent", sent.Load())
	if n := wrong.Load(); n > 0 {
		t.Errorf("%d answers of another route's listener", n)
	}
}

func standing(t *testing.T, steered bool) string {
	t.Helper()
	var blocks []string
	names := []string{"ip popcan_dns", "ip6 popcan_dns", "inet popcan_route"}
	if steered {
		names = append(names, "inet popcan_kept")
	}
	for _, name := range names {
		out, err := exec.Command("sh", "-c", "nft list table "+name).Output()
		if err != nil {
			continue
		}
		for _, b := range strings.Split(string(out), "\n\t}") {
			b = strings.TrimSpace(strings.TrimPrefix(b, "table "+name+" {"))
			if strings.HasPrefix(b, "map ") {
				els := strings.FieldsFunc(b, func(r rune) bool { return r == ',' || r == '\n' || r == '{' || r == '}' })
				for i := range els {
					els[i] = strings.TrimSpace(els[i])
				}
				slices.Sort(els)
				b = strings.Join(els, "\n")
			}
			blocks = append(blocks, name+" "+b)
		}
	}
	slices.Sort(blocks)
	return strings.Join(blocks, "\n")
}

func TestKernelRulesAfterAnyOthers(t *testing.T) {
	d, _ := sharedPorts(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	const some = `"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303}],"mitm":{"tcp":8181,"ports":[443,7000]},"dns":{"port":7053}`
	states := []string{
		`{}`,
		`{` + some + `,"uids":{"10130":{"dns":true}}}`,
		`{` + some + `,"uids":{"10123":{"route":"pl"},"10124":{"route":"de"}}}`,
		`{` + some + `,"uids":{"10123":{"route":"de"},"10124":{"mitm":true},"10130":{"dns":true}}}`,
		`{` + some + `,"default":{"reject":true},"uids":{"10124":{"route":"de"},"10130":{}}}`,
		`{` + some + `,"default":{"route":"pl","mitm":true},"uids":{"10124":{"route":"de"},"10130":{"dns":true}}}`,
		`{"routes":[{"id":"fr","tcp":7105,"dns":7305}],"uids":{"10124":{"route":"fr"}}}`,
	}
	less := d.caps
	less.Zones, less.Led, less.TProxy = false, false, false
	var all []Ruleset
	for _, s := range states {
		st, err := decodeState([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, compile(st, d.caps), compile(st, less))
	}
	clear := func() {
		for _, name := range []string{"ip popcan_dns", "ip6 popcan_dns", "inet popcan_route", "inet popcan_kept"} {
			_ = exec.Command("sh", "-c", "nft delete table "+name).Run()
		}
	}
	apply := func(rs Ruleset) string {
		t.Helper()
		if err := (linuxKernel{}).apply(rs); err != nil {
			t.Fatal(err)
		}
		return standing(t, !rs.empty())
	}
	alone := make([]string, len(all))
	for i, rs := range all {
		clear()
		alone[i] = apply(rs)
	}
	for i := range all {
		for j := range all {
			apply(all[i])
			if got := apply(all[j]); got != alone[j] {
				t.Errorf("rules %d after %d:\n%s\nwant\n%s", j, i, got, alone[j])
			}
		}
	}
	if logged.Len() > 0 {
		t.Errorf("not in place: %s", logged.String())
	}
	for _, other := range []string{
		"add chain inet popcan_route unknown { type filter hook output priority 5; policy drop; }",
		"add chain inet popcan_route unknown { type filter hook output priority 5; }; add rule inet popcan_route unknown drop",
		"add chain inet popcan_route closed_out { type filter hook output priority 7; policy drop; }",
		"add chain inet popcan_route nat_out { type filter hook output priority 0; }",
		"add chain inet popcan_route closed_out; add rule inet popcan_route closed_out drop",
		"add chain inet popcan_route closed { type filter hook output priority 5; }",
		"add chain inet popcan_route closed_out { type filter hook output priority -90; policy drop; }",
		"add set inet popcan_route closed_policy { type ipv4_addr; }",
		"add map inet popcan_route closed_policy { type uid : verdict; elements = { 10026 : drop }; }",
		"add chain inet popcan_route closed; add map inet popcan_route old { type uid : verdict; elements = { 10026 : goto closed }; }; add chain inet popcan_route x { type filter hook output priority 5; }; add rule inet popcan_route x meta skuid vmap @old",
		"add table ip popcan_dns; add chain ip popcan_dns out { type filter hook output priority 5; policy drop; }",
	} {
		for j := range all {
			clear()
			if out, err := exec.Command("nft", "add table inet popcan_route; "+other).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v %s", other, err, out)
			}
			if got := apply(all[j]); got != alone[j] {
				t.Errorf("rules %d after %s:\n%s\nwant\n%s", j, other, got, alone[j])
			}
		}
	}
	t.Logf("%s", logged.String())
}

func TestKernelClosesStay(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	answering(t, "fr", 7105)
	apply(sharedUIDs)
	for _, how := range []string{"reads and resets", "resets unread", "closes unread", "reads and closes", "direct, resets"} {
		t.Run(how, func(t *testing.T) {
			closes, uids := 6000, []int{10123, 10124, 10125}
			if strings.Contains(how, "direct") {
				closes, uids = 600, []int{10026, 1000, 0}
			}
			left := sniff(t)
			for i := range closes {
				fam, to := sockAddr([]string{farAddr, farAddr6}[i/3%2], 7000)
				fd := socketAs(t, uids[i%3], fam, unix.SOCK_STREAM, 0)
				_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 300000})
				if strings.Contains(how, "resets") {
					_ = unix.SetsockoptLinger(fd, unix.SOL_SOCKET, unix.SO_LINGER, &unix.Linger{Onoff: 1})
				}
				if err := connect(fd, to); err != nil {
					t.Errorf("connection %d: %v", i, err)
				}
				_, _ = unix.Write(fd, []byte("hi"))
				if strings.Contains(how, "reads") {
					_, _ = read(fd, make([]byte, 8))
				}
				unix.Close(fd)
			}
			kinds, resets := map[string]int{}, 0
			for _, p := range left() {
				if p.proto == tcp {
					if p.flags&4 != 0 {
						resets++
					}
					kinds[fmt.Sprintf("flags %#02x, %d bytes", p.flags, p.size)]++
				}
			}
			if strings.Contains(how, "direct") {
				if resets < closes {
					t.Errorf("%d of %d direct connections reset: %v", resets, closes, kinds)
				}
			} else if len(kinds) > 0 {
				t.Errorf("left after %d connections: %v", closes, kinds)
			}
		})
	}
}

func TestKernelRulesBesideOthers(t *testing.T) {
	d, _ := sharedPorts(t)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	g, err := buildGuard(Container{Interfaces: []Iface{{Name: "far9", Prefixes: []string{"192.0.2.1/24"}}}}, GuardConfig{Ports: []int{9000}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	var wg sync.WaitGroup
	wg.Go(func() {
		for !stop.Load() {
			if err := applyGuardTable(g); err != nil {
				t.Errorf("guard: %v", err)
			}
		}
	})
	wg.Go(func() {
		for !stop.Load() {
			if out, err := exec.Command("nft", "add table inet other; add chain inet other out { type filter hook output priority 0; }; add rule inet other out counter; delete table inet other").CombinedOutput(); err != nil {
				t.Errorf("another table: %v %s", err, out)
			}
		}
	})
	defer wg.Wait()
	defer stop.Store(true)
	var all []Ruleset
	var alone []string
	for _, s := range []string{
		`{}`,
		`{"routes":[{"id":"pl","tcp":7102,"udp":7222}],"dns":{"port":7053},"uids":{"10123":{"route":"pl"},"10130":{"dns":true}}}`,
		`{"routes":[{"id":"de","tcp":7103,"dns":7303}],"uids":{"10123":{"route":"de"}}}`,
	} {
		st, err := decodeState([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, compile(st, d.caps))
	}
	for i := range 200 {
		rs := all[i%3]
		if err := (linuxKernel{}).apply(rs); err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
		got := standing(t, !rs.empty())
		if i < 3 {
			alone = append(alone, got)
		} else if got != alone[i%3] {
			t.Fatalf("change %d:\n%s\nwant\n%s", i, got, alone[i%3])
		}
	}
	if logged.Len() > 0 {
		t.Errorf("not in place: %d lines, %.300s", strings.Count(logged.String(), "\n"), logged.String())
	}
}
