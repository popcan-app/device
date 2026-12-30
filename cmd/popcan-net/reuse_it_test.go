//go:build it && linux

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const reusedState = `{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"de","tcp":7313,"dns":7323},{"id":"fr","tcp":7105,"dns":7305}],"mitm":{"tcp":8191,"ports":[7000]},"dns":{"port":7053},"uids":{"10123":{"route":"pl"},"10124":{"route":"de"},"10125":{"route":"fr"},"10130":{"dns":true},"10131":{"route":"direct","mitm":true},"10026":{}}}`

func applyState(t *testing.T, state string) {
	t.Helper()
	s, err := decodeState([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	if err := (linuxKernel{}).apply(compile(s, probe())); err != nil {
		t.Fatal(err)
	}
}

func resetting(t *testing.T, port int) *atomic.Int64 {
	t.Helper()
	var asked atomic.Int64
	for _, ip := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				asked.Add(1)
				_, _ = c.Read(make([]byte, 64))
				_ = c.(*net.TCPConn).SetLinger(0)
				_ = c.Close()
			}
		}()
	}
	return &asked
}

func silent(t *testing.T, port int) {
	t.Helper()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		fam, at := sockAddr(ip, port)
		l, err := unix.Socket(fam, unix.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { unix.Close(l) })
		if err := unix.Bind(l, at); err != nil {
			t.Fatal(err)
		}
		if err := unix.Listen(l, 0); err != nil {
			t.Fatal(err)
		}
		fd, err := unix.Socket(fam, unix.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { unix.Close(fd) })
		if err := connect(fd, at); err != nil {
			t.Fatal(err)
		}
	}
}

func TestKernelReusedPortCut(t *testing.T) {
	sharedPorts(t)
	applyState(t, reusedState)
	asked := resetting(t, 7323)
	port := 31000
	for _, kept := range []string{"0", "10"} {
		if err := os.WriteFile(cutTimeout, []byte(kept), 0); err != nil {
			t.Fatal(err)
		}
		for _, ip := range []string{farAddr, farAddr6} {
			for _, o := range sharedOwners {
				if o.want == "de" {
					continue
				}
				port++
				if got := askFrom(t, 10124, port, unix.SOCK_STREAM, ip); got != unix.ECONNRESET.Error() {
					t.Fatalf("%s: the listener that resets: %q", ip, got)
				}
				before := asked.Load()
				got := askFrom(t, o.uid, port, unix.SOCK_STREAM, ip)
				if got != o.want && !(kept != "0" && refused(got)) {
					t.Errorf("%s, entries kept %s s: uid %d after a connection its listener cut: %q, want %q", ip, kept, o.uid, got, o.want)
				}
				if asked.Load() != before {
					t.Errorf("%s, entries kept %s s: uid %d reached the listener of another", ip, kept, o.uid)
				}
			}
		}
	}
}

func TestKernelReusedPortUnanswered(t *testing.T) {
	sharedPorts(t)
	applyState(t, reusedState)
	silent(t, 7323)
	port := 32000
	for _, ip := range []string{farAddr, farAddr6} {
		for _, o := range sharedOwners {
			if o.want == "de" {
				continue
			}
			port++
			if got := askBriefly(t, 10124, port, unix.SOCK_STREAM, ip); got != unix.EINPROGRESS.Error() && got != unix.EALREADY.Error() && got != unix.EAGAIN.Error() {
				t.Fatalf("%s: the listener that is silent: %q", ip, got)
			}
			if got := askFrom(t, o.uid, port, unix.SOCK_STREAM, ip); !refused(got) {
				t.Errorf("%s: uid %d after a connection nobody answered: %q", ip, o.uid, got)
			}
			if got := askFrom(t, o.uid, port+100, unix.SOCK_STREAM, ip); got != o.want {
				t.Errorf("%s: uid %d on a port of its own: %q", ip, o.uid, got)
			}
		}
	}
}

func TestKernelReusedPortTimeWait(t *testing.T) {
	sharedPorts(t)
	applyState(t, reusedState)
	if err := os.WriteFile("/proc/sys/net/ipv4/tcp_tw_reuse", []byte("1"), 0); err != nil {
		t.Fatal(err)
	}
	var open atomic.Bool
	closing(t, 7323, &open)
	port := 33000
	for _, first := range []int{1000, 10124} {
		for _, half := range []bool{false, true} {
			if first == 1000 && half {
				continue
			}
			open.Store(half)
			ports := map[string]int{}
			for _, ip := range []string{farAddr, farAddr6} {
				ports[ip] = port
				for n := range sharedOwners {
					fam, to := sockAddr(ip, 53)
					fd := resolverSocket(t, first, fam, unix.SOCK_STREAM, port+n)
					if got := ask(fd, to); got != map[int]string{1000: "network", 10124: "de"}[first] {
						t.Fatalf("%s: uid %d: %q", ip, first, got)
					}
					unix.Close(fd)
				}
				port += 100
			}
			time.Sleep(1200 * time.Millisecond)
			for ip, at := range ports {
				for n, o := range sharedOwners {
					if got := askFrom(t, o.uid, at+n, unix.SOCK_STREAM, ip); got != o.want && !(half && refused(got)) {
						t.Errorf("%s: uid %d on a port uid %d has closed, its listener has not: %t: %q, want %q", ip, o.uid, first, half, got, o.want)
					}
				}
			}
		}
	}
}

func closing(t *testing.T, port int, open *atomic.Bool) {
	t.Helper()
	for _, ip := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go func() {
					b := make([]byte, 64)
					_, _ = c.Read(b)
					_, _ = c.Write([]byte("de"))
					_, _ = c.Read(b)
					if open.Load() {
						t.Cleanup(func() { c.Close() })
						return
					}
					_ = c.Close()
				}()
			}
		}()
	}
}

func connectAs(t *testing.T, uid, port int, ip string, connectWait unix.Timeval) error {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := unix.Setfsuid(uid); err != nil {
		t.Fatal(err)
	}
	fam, to := sockAddr(ip, 7000)
	fd, err := unix.Socket(fam, unix.SOCK_STREAM, 0)
	if back := unix.Setfsuid(0); back != nil {
		t.Fatal(back)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_SNDTIMEO, &connectWait)
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 300000})
	_, local := sockAddr(map[int]string{unix.AF_INET: "0.0.0.0", unix.AF_INET6: "::"}[fam], port)
	if err := unix.Bind(fd, local); err != nil {
		t.Fatal(err)
	}
	if err := connect(fd, to); err != nil {
		return err
	}
	if _, err := unix.Write(fd, []byte("hi")); err != nil {
		return err
	}
	_, err = read(fd, make([]byte, 8))
	return err
}

func TestKernelReusedPortOfAnyConnection(t *testing.T) {
	sharedPorts(t)
	applyState(t, reusedState)
	asked := map[string]*atomic.Int64{"de": resetting(t, 7313), "mitm": resetting(t, 8191)}
	silent(t, 7105)
	port := 36000
	for _, kept := range []string{"0", "10"} {
		if err := os.WriteFile(cutTimeout, []byte(kept), 0); err != nil {
			t.Fatal(err)
		}
		for _, ip := range []string{farAddr, farAddr6} {
			for _, first := range []int{10124, 10131, 10125} {
				for _, o := range []struct {
					uid  int
					want string
				}{{1000, ""}, {10026, ""}, {10124, "de"}, {10131, "mitm"}} {
					if first == o.uid {
						continue
					}
					port++
					wait := unix.Timeval{Sec: synRepeated}
					if first == 10125 {
						wait = unix.Timeval{Usec: 300000}
					}
					if err := connectAs(t, first, port, ip, wait); err == nil {
						t.Fatalf("%s: uid %d was not cut", ip, first)
					}
					before := map[string]int64{"de": asked["de"].Load(), "mitm": asked["mitm"].Load()}
					err := connectAs(t, o.uid, port, ip, unix.Timeval{Sec: synRepeated})
					what := fmt.Sprintf("%s, entries kept %s s: uid %d after uid %d", ip, kept, o.uid, first)
					for name, n := range asked {
						if name != o.want && n.Load() != before[name] {
							t.Errorf("%s reached %s: %v", what, name, err)
						}
					}
					if err != nil && refused(err.Error()) {
						if first != 10125 && kept == "0" {
							t.Errorf("%s: %v", what, err)
						}
						continue
					}
					if first == 10125 {
						t.Errorf("%s, whose listener is silent: %v, want a refusal", what, err)
					}
					if o.want != "" && asked[o.want].Load() == before[o.want] {
						t.Errorf("%s did not reach %s: %v", what, o.want, err)
					}
					if o.want == "" && err != unix.EAGAIN {
						t.Errorf("%s did not reach the network: %v", what, err)
					}
				}
			}
		}
	}
}

func TestKernelTranslatedByOthers(t *testing.T) {
	sharedPorts(t)
	applyState(t, reusedState)
	l, err := net.Listen("tcp", "127.0.0.11:7411")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 64))
			_, _ = c.Write([]byte("runtime"))
			_ = c.Close()
		}
	}()
	add := exec.Command("nft", "add table ip runtime; add chain ip runtime out { type nat hook output priority -100; }; add rule ip runtime out ip daddr 127.0.0.11 tcp dport 53 dnat to 127.0.0.11:7411")
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("nft", "delete table ip runtime").Run() })
	for n, o := range sharedOwners {
		if got := askFrom(t, o.uid, 34000+n, unix.SOCK_STREAM, "127.0.0.11"); got != "runtime" {
			t.Errorf("uid %d at the container runtime's resolver: %q", o.uid, got)
		}
	}
}
