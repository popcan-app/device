//go:build it && linux

package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const (
	farAddr  = "198.51.100.2"
	farAddr6 = "fd99::2"
)

func say(err error) {
	if err != nil {
		fmt.Print("error ", err)
		return
	}
	fmt.Print("ok")
}

func echo(addr string) error {
	ip, fam, proto, typ := net.ParseIP(addr), unix.AF_INET, unix.IPPROTO_ICMP, byte(8)
	if ip.To4() == nil {
		fam, proto, typ = unix.AF_INET6, unix.IPPROTO_ICMPV6, 128
	}
	fd, err := unix.Socket(fam, unix.SOCK_DGRAM, proto)
	if err != nil {
		return err
	}
	var to unix.Sockaddr = &unix.SockaddrInet6{Addr: [16]byte(ip.To16())}
	if fam == unix.AF_INET {
		to = &unix.SockaddrInet4{Addr: [4]byte(ip.To4())}
	}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1})
	if err := unix.Sendto(fd, []byte{typ, 0, 0, 0, 0, 0, 0, 1, 'h', 'i'}, 0, to); err != nil {
		return err
	}
	_, err = unix.Read(fd, make([]byte, 64))
	return err
}

func closedClient(mode, addr string) {
	switch mode {
	case "ping":
		say(echo(addr))
	case "hold":
		c, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err != nil {
			say(err)
			return
		}
		fmt.Println("connected")
		for range 200 {
			if _, err := c.Write([]byte("tick")); err != nil {
				fmt.Print("cut")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		fmt.Print("alive")
	case "bind-tcp":
		l, err := net.Listen("tcp", addr)
		say(err)
		if err == nil {
			_ = l.Close()
		}
	case "bind-udp":
		l, err := net.ListenPacket("udp", addr)
		say(err)
		if err == nil {
			_ = l.Close()
		}
	case "squat-tcp":
		l, err := net.Listen("tcp", addr)
		if err != nil {
			say(err)
			return
		}
		fmt.Println("bound")
		_ = l.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
		_, err = l.Accept()
		say(err)
	case "squat-udp":
		l, err := net.ListenPacket("udp", addr)
		if err != nil {
			say(err)
			return
		}
		fmt.Println("bound")
		_ = l.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _, err = l.ReadFrom(make([]byte, 64))
		say(err)
	case "far":
		for exec.Command("ip", "link", "show", "far1").Run() != nil {
			time.Sleep(20 * time.Millisecond)
		}
		for _, args := range [][]string{{"addr", "add", farAddr + "/24", "dev", "far1"}, {"-6", "addr", "add", farAddr6 + "/64", "dev", "far1", "nodad"}, {"link", "set", "far1", "up"}, {"link", "set", "lo", "up"}} {
			if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
				fmt.Printf("ip %v: %v %s\n", args, err, out)
			}
		}
		dns, err := net.ListenPacket("udp", ":53")
		if err != nil {
			say(err)
			return
		}
		pc, err := net.ListenPacket("udp", ":7000")
		if err != nil {
			say(err)
			return
		}
		for _, c := range []net.PacketConn{dns, pc} {
			go func() {
				b := make([]byte, 64)
				for {
					n, from, err := c.ReadFrom(b)
					if err != nil {
						continue
					}
					to := *from.(*net.UDPAddr)
					if port, ok := strings.CutPrefix(string(b[:n]), "knock "); ok {
						to.Port, _ = strconv.Atoi(port)
						_, _ = dns.WriteTo([]byte("knock"), &to)
					}
					_, _ = c.WriteTo(b[:n], from)
				}
			}()
		}
		dl, err := net.Listen("tcp", ":53")
		if err != nil {
			say(err)
			return
		}
		go func() {
			for {
				c, err := dl.Accept()
				if err != nil {
					return
				}
				go func() {
					_, _ = io.Copy(c, c)
					_ = c.Close()
				}()
			}
		}()
		l, err := net.Listen("tcp", ":7000")
		if err != nil {
			say(err)
			return
		}
		fmt.Println("ready")
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(io.Discard, c) }()
		}
	}
}

type running struct {
	cmd *exec.Cmd
	out io.Reader
}

func startAs(t *testing.T, bin string, uid uint32, mode, addr string, flags uintptr) *running {
	t.Helper()
	cmd := exec.Command(bin, "-test.run=^TestHelperClient$")
	cmd.Env = append(os.Environ(), "GODEBUG=multipathtcp=0", "POPCAN_NET_CLIENT="+mode, "POPCAN_NET_ADDR="+addr)
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: flags, Credential: &syscall.Credential{Uid: uid, Gid: uid}}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return &running{cmd, out}
}

func (r *running) line(t *testing.T, want string) {
	t.Helper()
	var b []byte
	c := make([]byte, 1)
	for {
		if n, err := r.out.Read(c); n == 0 || err != nil {
			t.Fatalf("client said %q, want %q", b, want)
		}
		if c[0] == '\n' {
			break
		}
		b = append(b, c[0])
	}
	if string(b) != want {
		t.Fatalf("client said %q, want %q", b, want)
	}
}

func (r *running) rest(t *testing.T) string {
	t.Helper()
	b, _ := io.ReadAll(r.out)
	return string(b)
}

func farNet(t *testing.T, bin string) {
	t.Helper()
	far := startAs(t, bin, 0, "far", "", syscall.CLONE_NEWNET)
	for _, args := range [][]string{{"link", "add", "far0", "type", "veth", "peer", "name", "far1", "netns", strconv.Itoa(far.cmd.Process.Pid)},
		{"addr", "add", "198.51.100.1/24", "dev", "far0"}, {"-6", "addr", "add", "fd99::1/64", "dev", "far0", "nodad"}, {"link", "set", "far0", "up"}} {
		if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
			t.Fatalf("ip %v: %v %s", args, err, out)
		}
	}
	t.Cleanup(func() { _ = exec.Command("ip", "link", "del", "far0").Run() })
	far.line(t, "ready")
}

func TestKernelClosed(t *testing.T) {
	bin := copyExecutable(t)
	farNet(t, bin)
	caps := probe()
	if !caps.Redirect || !caps.TProxy {
		t.Fatalf("available %+v", caps)
	}
	d := &daemon{k: linuxKernel{}, caps: caps, path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	apply := func(state string) {
		t.Helper()
		r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7103,"dns":7303}],"mitm":{"tcp":8181,"ports":[7000]},` + state + `}}`))
		if !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	far := farAddr + ":7000"
	far6 := "[" + farAddr6 + "]:7000"
	direct := func(uid uint32, want bool) {
		t.Helper()
		for _, c := range [][2]string{{"tcp", far}, {"tcp", far6}, {"udp", far}, {"udp", far6}, {"ping", farAddr}, {"ping", farAddr6}} {
			start := time.Now()
			out := runAs(t, bin, uid, c[0], c[1])
			if (out == "ok") != want {
				t.Errorf("uid %d %s %s: %s, want direct %t", uid, c[0], c[1], out, want)
			}
			if !want && c[0] == "tcp" && time.Since(start) > 900*time.Millisecond {
				t.Errorf("uid %d %s %s timed out instead of being refused: %s", uid, c[0], c[1], out)
			}
		}
	}
	for _, uid := range []uint32{10026, 10124, 99001} {
		direct(uid, true)
	}

	apply(`"uids":{"10123":{"route":"pl"},"20123":{"route":"pl"}}`)
	for _, uid := range []uint32{10123, 20123, 90001, 99001} {
		direct(uid, false)
	}
	for _, uid := range []uint32{0, 1000, 10026} {
		direct(uid, true)
	}

	apply(`"default":{"reject":true},"uids":{"10026":{},"10123":{"route":"pl"}}`)
	for _, uid := range []uint32{10777, 20777, 99001} {
		direct(uid, false)
	}
	for _, uid := range []uint32{0, 10026} {
		direct(uid, true)
	}

	apply(`"default":{"route":"pl"},"uids":{"10026":{},"10125":{"route":"direct","mitm":true}}`)
	for _, uid := range []uint32{10777, 20777} {
		direct(uid, false)
	}
	direct(10026, true)
	tcpPL, udpPL := acceptOne(t, 7102), tproxyOne(t, 7222)
	if out := runAs(t, bin, 10777, "tcp", far); out != "ok" {
		t.Errorf("an unlisted app on the default route: %s", out)
	}
	expect(t, tcpPL, far)
	runAs(t, bin, 10777, "udp", far)
	expect(t, udpPL, far)
	if out := runAs(t, bin, 10125, "ping", farAddr); out != "ok" {
		t.Errorf("ping of a direct app on the mitm: %s", out)
	}
}

func TestKernelMoved(t *testing.T) {
	bin := copyExecutable(t)
	farNet(t, bin)
	acceptOne(t, 7102)
	far := farAddr + ":7000"
	routes := `{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"mitm":{"tcp":8181,"ports":[7000]},`
	for _, tt := range []struct {
		name, state string
		rules, kill bool
		want        string
	}{
		{"to a route", `"uids":{"10123":{"route":"pl"}}}`, true, true, "cut"},
		{"to a route by the rules alone", `"uids":{"10123":{"route":"pl"}}}`, true, false, "cut"},
		{"to a route by closing it alone", `"uids":{"10123":{"route":"pl"}}}`, false, true, "cut"},
		{"to the default route", `"default":{"route":"pl"},"uids":{"10026":{}}}`, true, true, "cut"},
		{"to the mitm by closing it alone", `"uids":{"10123":{"mitm":true}}}`, false, true, "cut"},
		{"to the mitm by the rules alone", `"uids":{"10123":{"mitm":true}}}`, true, false, "cut"},
		{"another app moves", `"uids":{"10124":{"route":"pl"}}}`, true, true, "alive"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			k := linuxKernel{}
			_ = k.apply(Ruleset{})
			t.Cleanup(func() { _ = k.apply(Ruleset{}) })
			c := startAs(t, bin, 10123, "hold", far, 0)
			c.line(t, "connected")
			s, err := decodeState([]byte(routes + tt.state))
			if err != nil {
				t.Fatal(err)
			}
			if tt.rules {
				if err := k.apply(compile(s, probe())); err != nil {
					t.Fatal(err)
				}
			}
			if tt.kill {
				n, err := k.destroy(moved(State{}, s))
				if err != nil || !tt.rules && n != 1 || tt.want == "alive" && n != 0 {
					t.Errorf("closed %d connections: %v", n, err)
				}
			}
			if got := c.rest(t); got != tt.want {
				t.Errorf("connection %s, want %s", got, tt.want)
			}
		})
	}
}

func TestKernelSquat(t *testing.T) {
	bin := copyExecutable(t)
	g := linuxGuard{}
	tcpSquat, udpSquat := startAs(t, bin, 10123, "squat-tcp", "0.0.0.0:7102", 0), startAs(t, bin, 10123, "squat-udp", "0.0.0.0:7102", 0)
	tcpSquat.line(t, "bound")
	udpSquat.line(t, "bound")
	if err := g.refuseBinds([]int{5555, 7102, 40000}); err != nil {
		t.Fatal(err)
	}
	if err := g.evict([]int{5555, 7102, 40000}); err != nil {
		t.Fatal(err)
	}
	if err := g.refuseBinds([]int{5555, 7102, 40000}); err != nil {
		t.Fatalf("again: %v", err)
	}
	if b, err := os.ReadFile(reservedPorts); err != nil || !portListed(string(b), 40000) {
		t.Errorf("reserved ports %q %v", b, err)
	}
	for _, network := range []string{"tcp", "udp"} {
		c, err := net.DialTimeout(network, "127.0.0.1:7102", time.Second)
		if err == nil {
			_, _ = c.Write([]byte("secret"))
			_ = c.Close()
		}
		if network == "tcp" && err == nil {
			t.Error("an app that held the port before still accepts")
		}
	}
	if got := udpSquat.rest(t); !strings.Contains(got, "abort") {
		t.Errorf("an app that held the udp port before: %s", got)
	}
	for _, uid := range []uint32{10123, 20123, 99001, 1010123} {
		for _, mode := range []string{"bind-tcp", "bind-udp"} {
			for _, addr := range []string{"0.0.0.0:7102", "127.0.0.1:7102", "127.0.0.2:40000", "[::]:7102", "[::1]:5555"} {
				if out := runAs(t, bin, uid, mode, addr); !strings.Contains(out, "not permitted") {
					t.Errorf("uid %d %s %s: %s", uid, mode, addr, out)
				}
			}
			for _, addr := range []string{"127.0.0.1:7103", "0.0.0.0:0"} {
				if out := runAs(t, bin, uid, mode, addr); out != "ok" {
					t.Errorf("uid %d %s %s: %s", uid, mode, addr, out)
				}
			}
		}
	}
	for _, uid := range []uint32{0, 1000, 65532} {
		for _, mode := range []string{"bind-tcp", "bind-udp"} {
			if out := runAs(t, bin, uid, mode, "127.0.0.1:40000"); out != "ok" {
				t.Errorf("uid %d %s: %s", uid, mode, out)
			}
		}
	}

	s, err := decodeState([]byte(`{"routes":[{"id":"pl","tcp":7102,"udp":7202}],"uids":{"10124":{"route":"pl"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := (linuxKernel{}).apply(compile(s, probe())); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = linuxKernel{}.apply(Ruleset{}) })
	thief := startAs(t, bin, 10125, "squat-udp", "0.0.0.0:7443", 0)
	thief.line(t, "bound")
	if out := runAs(t, bin, 10124, "udp", "192.0.2.9:7443"); !strings.HasPrefix(out, "error") {
		t.Errorf("udp of a routed app while its listener is down: %s", out)
	}
	if got := thief.rest(t); got == "ok" {
		t.Error("an app bound to the destination port received another app's datagram")
	}
}

func TestKernelOtherUsers(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	caps := probe()
	if !caps.DNS {
		t.Fatalf("available %+v", caps)
	}
	d := &daemon{k: linuxKernel{}, caps: caps, path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = d.k.apply(Ruleset{}) })
	apply := func(state string) {
		t.Helper()
		r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222}],"mitm":{"tcp":8181},` + state + `}}`))
		if !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	reach := func(uid uint32, want bool) {
		t.Helper()
		for _, c := range [][2]string{{"tcp", farAddr + ":7000"}, {"udp", "[" + farAddr6 + "]:7000"}, {"ping", farAddr}} {
			if out := runAs(t, bin, uid, c[0], c[1]); (out == "ok") != want {
				t.Errorf("uid %d %s %s: %s, want direct %t", uid, c[0], c[1], out, want)
			}
		}
	}
	apps, strangers := []uint32{1010123, 1020123, 25610123, 99910123}, []uint32{1099001, 99999001, 100000123}
	apply(`"uids":{"10123":{"mitm":true}}`)
	for _, uid := range slices.Concat(apps, strangers) {
		reach(uid, true)
	}
	for _, tt := range []struct {
		state string
		apps  bool
	}{{`"uids":{"10123":{"route":"pl"}}`, true}, {`"default":{"reject":true},"uids":{"10026":{}}`, false}} {
		apply(tt.state)
		for _, uid := range apps {
			reach(uid, tt.apps)
		}
		for _, uid := range strangers {
			reach(uid, false)
		}
		for _, uid := range []uint32{0, 1000, 10026, 65532, 101000, 1001000} {
			reach(uid, true)
		}
	}
}
