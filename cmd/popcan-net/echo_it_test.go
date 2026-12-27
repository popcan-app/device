//go:build it && linux

package main

import (
	"encoding/binary"
	"fmt"
	"maps"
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
	"time"

	"golang.org/x/sys/unix"
)

type uplink struct {
	mu   sync.Mutex
	seen map[string]int
	raw  map[string]string

	packets [][]byte
}

func describe(p []byte) (kind string, port int) {
	if len(p) < 20 {
		return "short", 0
	}
	fam, proto, body := "ip ", int(p[9]), []byte(nil)
	switch p[0] >> 4 {
	case 4:
		body = p[4*int(p[0]&15):]
	case 6:
		if len(p) < 40 {
			return "short", 0
		}
		fam, proto, body = "ip6 ", int(p[6]), p[40:]
	}
	switch {
	case proto == unix.IPPROTO_TCP && len(body) >= 20:
		names := ""
		for i, n := range []string{"fin ", "syn ", "rst ", "psh ", "ack "} {
			if body[13]&(1<<i) != 0 {
				names += n
			}
		}
		return fmt.Sprintf("%stcp %s%d bytes", fam, names, len(body)-4*int(body[12]>>4)), int(binary.BigEndian.Uint16(body))
	case proto == unix.IPPROTO_UDP && len(body) >= 8:
		return fam + "udp", int(binary.BigEndian.Uint16(body))
	case (proto == unix.IPPROTO_ICMP || proto == unix.IPPROTO_ICMPV6) && len(body) >= 8:
		about, at := body[8:], 20
		if fam == "ip6 " {
			at = 40
		}
		if len(about) >= at+4 {
			port = int(binary.BigEndian.Uint16(about[at+2:]))
		}
		return fmt.Sprintf("%sicmp type %d", fam, body[0]), port
	}
	return fmt.Sprintf("%sprotocol %d", fam, proto), 0
}

func watchUplink(t *testing.T, first, last int) *uplink {
	t.Helper()
	i, err := net.InterfaceByName("far0")
	if err != nil {
		t.Fatal(err)
	}
	all := binary.NativeEndian.Uint16(binary.BigEndian.AppendUint16(nil, unix.ETH_P_ALL))
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM, int(all))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, 64<<20)
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 100000})
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: all, Ifindex: i.Index}); err != nil {
		t.Fatal(err)
	}
	u := &uplink{seen: map[string]int{}, raw: map[string]string{}}
	stop, stopped := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(stop); <-stopped })
	go func() {
		defer close(stopped)
		b := make([]byte, 2048)
		for {
			select {
			case <-stop:
				return
			default:
			}
			n, from, err := unix.Recvfrom(fd, b, 0)
			ll, ok := from.(*unix.SockaddrLinklayer)
			if err != nil || !ok || ll.Pkttype != unix.PACKET_OUTGOING {
				continue
			}
			if kind, port := describe(b[:n]); port >= first && port <= last {
				u.mu.Lock()
				u.seen[kind]++
				u.raw[kind] = fmt.Sprintf("port %d: %x", port, b[:min(n, 80)])
				if port == 0 {
					u.packets = append(u.packets, slices.Clone(b[:n]))
				}
				u.mu.Unlock()
			}
		}
	}()
	return u
}

func (u *uplink) took() (int, string) {
	time.Sleep(300 * time.Millisecond)
	u.mu.Lock()
	defer u.mu.Unlock()
	all, text := 0, ""
	for _, k := range slices.Sorted(maps.Keys(u.seen)) {
		all += u.seen[k]
		text += fmt.Sprintf("\n%6d %s (%s)", u.seen[k], k, u.raw[k])
	}
	return all, text
}

func socketOf(t *testing.T, uid, fam, typ, port int) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := unix.SetfsuidRetUid(uid); err != nil {
		t.Error(err)
	}
	fd, err := unix.Socket(fam, typ, 0)
	if _, back := unix.SetfsuidRetUid(0); err != nil || back != nil {
		t.Error(err, back)
	}
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	for _, o := range []int{unix.SO_RCVTIMEO, unix.SO_SNDTIMEO} {
		_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, o, &unix.Timeval{Usec: 300000})
	}
	_, local := sockAddr(map[int]string{unix.AF_INET: "0.0.0.0", unix.AF_INET6: "::"}[fam], port)
	if err := unix.Bind(fd, local); err != nil {
		t.Error(err)
	}
	return fd
}

var ways = []string{"reads all", "leaves an answer unread", "resets", "resets at once", "shuts down first"}

func closeInto(t *testing.T, uid, port int, ip, way string) error {
	fam, to := sockAddr(ip, 7000)
	fd := socketOf(t, uid, fam, unix.SOCK_STREAM, port)
	defer unix.Close(fd)
	if way == "resets" || way == "resets at once" {
		_ = unix.SetsockoptLinger(fd, unix.SOL_SOCKET, unix.SO_LINGER, &unix.Linger{Onoff: 1})
	}
	if err := connect(fd, to); err != nil {
		return err
	}
	if _, err := unix.Write(fd, []byte("network")); err != nil {
		return err
	}
	b := make([]byte, 64)
	switch way {
	case "reads all":
		for n, err := read(fd, b); n > 0 && err == nil; n, err = read(fd, b) {
		}
	case "shuts down first":
		_ = unix.Shutdown(fd, unix.SHUT_WR)
		_, _ = read(fd, b)
	case "resets", "closes first":
		_, _ = read(fd, b)
	}
	return nil
}

func TestKernelClosesStayOnTheRoute(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	apply(sharedUIDs)
	u := watchUplink(t, 40000, 47999)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := map[string]int{}
	for w := range 8 {
		wg.Go(func() {
			for i := range 1000 {
				ip, way := []string{farAddr, farAddr6}[i%2], ways[i/2%len(ways)]
				if err := closeInto(t, []int{10123, 10124}[i/10%2], 40000+1000*w+i, ip, way); err != nil {
					mu.Lock()
					failed[way+": "+err.Error()]++
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	if len(failed) > 0 {
		t.Logf("not connected: %v", failed)
	}
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets of 8000 connections went past the route:%s", n, what)
	}
}

func TestKernelUnreadAnswersStayOnTheRoute(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	u := watchUplink(t, 48000, 48999)
	for i := range 400 {
		fam, to := sockAddr([]string{farAddr, farAddr6}[i%2], []int{53, 7000}[i/2%2])
		fd := socketOf(t, []int{10123, 10124}[i/4%2], fam, unix.SOCK_DGRAM, 48000+i)
		_ = unix.Sendto(fd, []byte("network"), 0, to)
		unix.Close(fd)
	}
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets about 400 datagrams went past the route:%s", n, what)
	}
}

func checksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for s > 0xffff {
		s = s>>16 + s&0xffff
	}
	return ^uint16(s)
}

func tcpPacket(from, to net.IP, fromPort, toPort int, flags byte) []byte {
	seg := make([]byte, 20)
	binary.BigEndian.PutUint16(seg, uint16(fromPort))
	binary.BigEndian.PutUint16(seg[2:], uint16(toPort))
	binary.BigEndian.PutUint32(seg[4:], 1000)
	binary.BigEndian.PutUint32(seg[8:], 2000)
	seg[12], seg[13] = 5<<4, flags
	binary.BigEndian.PutUint16(seg[14:], 1000)
	pseudo := slices.Concat([]byte(from), []byte(to), []byte{0, unix.IPPROTO_TCP, 0, 20}, seg)
	binary.BigEndian.PutUint16(seg[16:], checksum(pseudo))
	if len(from) == 4 {
		h := []byte{0x45, 0, 0, 40, 0, 0, 0, 0, 64, unix.IPPROTO_TCP, 0, 0}
		return slices.Concat(h, from, to, seg)
	}
	return slices.Concat([]byte{0x60, 0, 0, 0, 0, 20, unix.IPPROTO_TCP, 64}, from, to, seg)
}

func inject(t *testing.T, p []byte) {
	t.Helper()
	fam, to := unix.AF_INET, unix.Sockaddr(nil)
	if p[0]>>4 == 4 {
		to = &unix.SockaddrInet4{Addr: [4]byte(p[16:20])}
	} else {
		fam, to = unix.AF_INET6, &unix.SockaddrInet6{Addr: [16]byte(p[24:40])}
	}
	fd, err := unix.Socket(fam, unix.SOCK_RAW, unix.IPPROTO_RAW)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := unix.Sendto(fd, p, 0, to); err != nil {
		t.Fatal(err)
	}
}

func TestKernelLatePacketOfAListener(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	u := watchUplink(t, 49000, 49999)
	port := 49000
	for _, pair := range [][2]string{{farAddr, "198.51.100.1"}, {farAddr6, "fd99::1"}} {
		from, to := net.ParseIP(pair[0]), net.ParseIP(pair[1])
		if v := from.To4(); v != nil {
			from, to = v, to.To4()
		}
		for _, flags := range []byte{0x11, 0x10, 0x18, 0x12} {
			port++
			inject(t, tcpPacket(from, to, 7000, port, flags))
		}
	}
	if n, what := u.took(); n > 0 {
		t.Errorf("%d answers to 8 late packets went past the route:%s", n, what)
	}
}

func TestKernelAnswersOfDirectAppsLeave(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	u := watchUplink(t, 50000, 50999)
	for i := range 200 {
		fam, to := sockAddr([]string{farAddr, farAddr6}[i%2], 53)
		uid := []int{1000, 10026}[i/2%2]
		fd := socketOf(t, uid, fam, unix.SOCK_STREAM, 50000+i)
		_ = unix.SetsockoptLinger(fd, unix.SOL_SOCKET, unix.SO_LINGER, &unix.Linger{Onoff: 1})
		if err := connect(fd, to); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			_, _ = unix.Write(fd, []byte("network"))
		}
		unix.Close(fd)
		fd = socketOf(t, uid, fam, unix.SOCK_DGRAM, 50000+i)
		_ = unix.Sendto(fd, []byte("network"), 0, to)
		unix.Close(fd)
	}
	_, what := u.took()
	t.Logf("sent:%s", what)
	for _, kind := range []string{"ip tcp rst 0 bytes", "ip6 tcp rst 0 bytes", "ip icmp type 3", "ip6 icmp type 1"} {
		if u.seen[kind] == 0 {
			t.Errorf("no %s left for the network", kind)
		}
	}
}

func unfinished(t *testing.T, port int) (n int) {
	t.Helper()
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n")[1:] {
			c := strings.Fields(line)
			if len(c) > 3 && strings.HasSuffix(c[1], fmt.Sprintf(":%04X", port)) && slices.Contains([]string{"04", "09", "0B"}, c[3]) {
				n++
			}
		}
	}
	return n
}

func TestKernelListenerSeesTheClose(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	var open atomic.Bool
	closing(t, 7103, &open)
	for i := range 400 {
		if err := closeInto(t, 10124, 51000+i, []string{farAddr, farAddr6}[i%2], "closes first"); err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
	}
	time.Sleep(150 * time.Millisecond)
	if n := unfinished(t, 7103); n > 0 {
		t.Errorf("the listener still waits for the end of %d of 400 connections", n)
	}
}

func nft(t *testing.T, script string) {
	t.Helper()
	if out, err := exec.Command("nft", script).CombinedOutput(); err != nil {
		t.Fatalf("nft %s: %v %s", script, err, out)
	}
}

func TestKernelClosedBeforeTheRoute(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(`"10124":{"route":"de"}`)
	nft(t, "add table inet hold; add chain inet hold post { type filter hook postrouting priority 300; }; add rule inet hold post tcp sport 52000-52010 tcp flags & (fin | psh) != 0 drop")
	t.Cleanup(func() { _ = exec.Command("nft", "delete table inet hold").Run() })
	for i, ip := range []string{farAddr, farAddr6} {
		fam, to := sockAddr(ip, 7000)
		fd := socketOf(t, 10123, fam, unix.SOCK_STREAM, 52000+i)
		if err := connect(fd, to); err != nil {
			t.Fatal(err)
		}
		if _, err := unix.Write(fd, make([]byte, 500)); err != nil {
			t.Fatal(err)
		}
		unix.Close(fd)
	}
	apply(sharedUIDs)
	u := watchUplink(t, 52000, 52010)
	nft(t, "delete table inet hold")
	time.Sleep(1500 * time.Millisecond)
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets of connections closed before their app got a route:%s", n, what)
	}
}

func hammer(t *testing.T, workers, uid, first int, ip string, port int) (stop func() int64) {
	t.Helper()
	var asked atomic.Int64
	var over atomic.Bool
	var wg sync.WaitGroup
	for w := range workers {
		fam, to := sockAddr(ip, port)
		fd := socketOf(t, uid, fam, unix.SOCK_DGRAM, first+w)
		wg.Go(func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer unix.Close(fd)
			for !over.Load() {
				_ = unix.Sendto(fd, []byte("hi"), 0, to)
				asked.Add(1)
			}
		})
	}
	return func() int64 { over.Store(true); wg.Wait(); return asked.Load() }
}

func TestKernelSenderStaysHeldWhileRulesChange(t *testing.T) {
	d, _ := sharedPorts(t)
	apply := func(n int) {
		t.Helper()
		s, err := decodeState(fmt.Appendf(nil, `{"routes":[{"id":"pl","tcp":7102,"udp":7222}],"uids":{"10123":{"route":"pl"},"%d":{"route":"pl"}},"senders":[10024]}`, 10140+n%2))
		if err == nil {
			err = linuxKernel{}.apply(compile(s, d.caps))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	apply(0)
	u := watchUplink(t, 53000, 53999)
	stop := hammer(t, 2*runtime.NumCPU(), 10024, 53000, farAddr, 9)
	for n := range 100 {
		apply(n)
	}
	asked := stop()
	n, what := u.took()
	t.Logf("%d datagrams during 100 changes", asked)
	if n > 0 {
		t.Errorf("%d of a sender that is held left the device:%s", n, what)
	}
}

func TestKernelClosesWhileTheRouteChanges(t *testing.T) {
	_, apply := sharedPorts(t)
	for _, port := range []int{7103, 7105} {
		answering(t, strconv.Itoa(port), port)
	}
	states := []string{`"10124":{"route":"de"}`, `"10124":{"route":"fr"}`, `"10124":{"route":"pl"}`}
	apply(states[0] + `,"10026":{}`)
	u := watchUplink(t, 55000, 58999)
	var over atomic.Bool
	var wg sync.WaitGroup
	var closed atomic.Int64
	for w := range 4 {
		wg.Go(func() {
			for i := 0; !over.Load(); i++ {
				_ = closeInto(t, 10124, 55000+1000*w+i%1000, []string{farAddr, farAddr6}[i%2], ways[i/2%len(ways)])
				closed.Add(1)
			}
		})
	}
	for n := range 60 {
		apply(states[n%len(states)] + `,"10026":{}`)
	}
	over.Store(true)
	wg.Wait()
	t.Logf("%d connections", closed.Load())
	if n, what := u.took(); n > 0 {
		t.Errorf("%d packets went past the routes:%s", n, what)
	}
}

func TestKernelBorrowedAddress(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	const somebody, nobody = 7998, 7999
	listen(t, "[::]:7998")
	u := watchUplink(t, somebody, nobody)
	for i, borrowed := range []string{farAddr, farAddr6} {
		fam, from := sockAddr(borrowed, 59000)
		for _, c := range []struct{ typ, port int }{{unix.SOCK_DGRAM, nobody}, {unix.SOCK_STREAM, nobody}, {unix.SOCK_STREAM, somebody}} {
			fd := borrowing(t, 10123, fam, c.typ, from)
			_, to := sockAddr([]string{"198.51.100.1", "fd99::1"}[i], c.port)
			_ = connect(fd, to)
			_, _ = unix.Write(fd, []byte("secret"))
			unix.Close(fd)
		}
	}
	if n, what := u.took(); n > 0 {
		t.Errorf("%d answers went to an address an app had borrowed:%s", n, what)
	}
}

func borrowing(t *testing.T, uid, fam, typ int, from unix.Sockaddr) int {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := unix.SetfsuidRetUid(uid); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Socket(fam, typ, 0)
	if _, back := unix.SetfsuidRetUid(0); err != nil || back != nil {
		t.Fatal(err, back)
	}
	level, freebind := unix.SOL_IP, unix.IP_FREEBIND
	if fam == unix.AF_INET6 {
		level, freebind = unix.SOL_IPV6, unix.IPV6_FREEBIND
	}
	if err := unix.SetsockoptInt(fd, level, freebind, 1); err != nil {
		t.Fatal(err)
	}
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_SNDTIMEO, &unix.Timeval{Usec: 300000})
	if err := unix.Bind(fd, from); err != nil {
		t.Fatal(err)
	}
	return fd
}

func TestKernelAnswersAfterTheRouteEnded(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	for i, then := range []string{``, `"10130":{"dns":true}`} {
		t.Run(then, func(t *testing.T) {
			first := 51000 + 1000*i
			apply(sharedUIDs)
			u := watchUplink(t, first, first+999)
			var open []int
			for n := range 480 {
				fam, to := sockAddr([]string{farAddr, farAddr6}[n%2], 7000)
				fd := socketOf(t, []int{10123, 10124}[n/2%2], fam, unix.SOCK_STREAM, first+n)
				if err := connect(fd, to); err != nil {
					t.Fatal(err)
				}
				open = append(open, fd)
			}
			apply(then)
			for n, fd := range open {
				_, _ = unix.Write(fd, []byte("network"))
				if n%3 > 0 {
					if got, err := read(fd, make([]byte, 16)); err == nil && got > 0 {
						t.Errorf("connection %d is open after its route ended: %d bytes", n, got)
					}
				}
				if n%3 > 1 {
					_ = unix.SetsockoptLinger(fd, unix.SOL_SOCKET, unix.SO_LINGER, &unix.Linger{Onoff: 1})
				}
				unix.Close(fd)
			}
			for n, pair := range [][2]string{{farAddr, "198.51.100.1"}, {farAddr6, "fd99::1"}} {
				from, to := net.ParseIP(pair[0]), net.ParseIP(pair[1])
				if v := from.To4(); v != nil {
					from, to = v, to.To4()
				}
				for f, flags := range []byte{0x11, 0x10, 0x18, 0x12} {
					inject(t, tcpPacket(from, to, 7000, first+500+10*n+f, flags))
				}
			}
			if n, what := u.took(); n > 0 {
				t.Errorf("%d packets went past the route that ended:%s", n, what)
			}
		})
	}
}

func TestKernelLongLivedConnections(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	for _, name := range []string{"established", "close_wait", "fin_wait"} {
		if err := os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_"+name, []byte("1"), 0); err != nil {
			t.Fatal(err)
		}
	}
	const other = `"10123":{"route":"pl"},"10124":{"route":"de"},"10127":{"route":"de"}`
	for i, way := range []string{"idle", "half closed", "rules changed", "route gone and back"} {
		for j, ip := range []string{farAddr, farAddr6} {
			t.Run(way+" "+ip, func(t *testing.T) {
				apply(sharedUIDs)
				port := 53000 + 10*i + j
				u := watchUplink(t, port, port)
				fam, to := sockAddr(ip, 7000)
				fd := socketOf(t, 10124, fam, unix.SOCK_STREAM, port)
				defer unix.Close(fd)
				if err := connect(fd, to); err != nil {
					t.Fatal(err)
				}
				switch way {
				case "rules changed":
					apply(other)
				case "route gone and back":
					apply(``)
					apply(sharedUIDs)
				}
				time.Sleep(3 * time.Second)
				_, werr := unix.Write(fd, []byte("network"))
				if way == "half closed" {
					_ = unix.Shutdown(fd, unix.SHUT_WR)
				}
				b := make([]byte, 16)
				n, err := read(fd, b)
				t.Logf("write %v, read %q %v", werr, b[:max(n, 0)], err)
				if way != "route gone and back" && (werr != nil || string(b[:max(n, 0)]) != "de") {
					t.Errorf("the connection broke: write %v, read %q %v", werr, b[:max(n, 0)], err)
				}
				if n, what := u.took(); n > 0 {
					t.Errorf("%d packets went past the route:%s", n, what)
				}
			})
		}
	}
}

func TestKernelServicesOfThePhone(t *testing.T) {
	_, apply := sharedPorts(t)
	listen(t, "0.0.0.0:7601")
	listen(t, "[::]:7602")
	echoUDP(t, "[::]:7603")
	for _, state := range []string{sharedUIDs, `"10130":{"dns":true}`, ``} {
		apply(state)
		for _, uid := range []int{10123, 10124, 10026, 1000} {
			for _, at := range []struct {
				ip       string
				tcp, udp int
			}{{"127.0.0.1", 7601, 7603}, {"198.51.100.1", 7601, 7603}, {"::1", 7602, 7603}, {"fd99::1", 7602, 7603}} {
				for _, open := range []bool{true, false} {
					for _, typ := range []int{unix.SOCK_STREAM, unix.SOCK_DGRAM} {
						port := map[int]int{unix.SOCK_STREAM: at.tcp, unix.SOCK_DGRAM: at.udp}[typ]
						if !open {
							port = 7699
						}
						fam, to := sockAddr(at.ip, port)
						fd := socketOf(t, uid, fam, typ, 0)
						err := connect(fd, to)
						if typ == unix.SOCK_DGRAM && err == nil {
							_, _ = unix.Write(fd, []byte("network"))
							_, err = read(fd, make([]byte, 16))
						}
						unix.Close(fd)
						if open && err != nil || !open && err != unix.ECONNREFUSED {
							t.Errorf("state %s: uid %d to %s port %d: %v", state, uid, at.ip, port, err)
						}
					}
				}
			}
		}
	}
}
