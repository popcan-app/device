//go:build it && linux

package main

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func open(t *testing.T, uid, typ, port int, ip string, to int) int {
	t.Helper()
	fam, at := sockAddr(ip, to)
	fd := socketOf(t, uid, fam, typ, port)
	t.Cleanup(func() { unix.Close(fd) })
	if err := connect(fd, at); err != nil {
		t.Fatalf("uid %d to %s port %d: %v", uid, ip, to, err)
	}
	return fd
}

func talk(fd int) (string, error) {
	if _, err := unix.Write(fd, []byte("network")); err != nil {
		return "", err
	}
	b := make([]byte, 16)
	n, err := read(fd, b)
	return string(b[:max(n, 0)]), err
}

func TestKernelRouteEndClosesItsConnections(t *testing.T) {
	_, apply := sharedPorts(t)
	answering(t, "de", 7103)
	answering(t, "home", 7601)
	for _, name := range []string{"established", "close_wait", "fin_wait"} {
		if err := os.WriteFile("/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_"+name, []byte("1"), 0); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("tcp", "0.0.0.0:7602")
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
				b := make([]byte, 16)
				if n, err := c.Read(b); n > 0 && err == nil {
					_, _ = c.Write([]byte("home"))
				}
			}()
		}
	}()
	for i, then := range []string{``, `"10130":{"dns":true}`, `"10125":{"route":"fr"}`} {
		t.Run(then, func(t *testing.T) {
			apply(sharedUIDs)
			first := 60000 + 100*i
			var ended []int
			for n, ip := range []string{farAddr, farAddr6} {
				ended = append(ended, open(t, 10123, unix.SOCK_STREAM, first+4*n, ip, 7000), open(t, 10124, unix.SOCK_STREAM, first+4*n+1, ip, 7000),
					open(t, 10123, unix.SOCK_DGRAM, first+4*n+2, ip, 7000))
				half := open(t, 10124, unix.SOCK_STREAM, first+4*n+3, ip, 7000)
				if _, err := unix.Write(half, []byte("half")); err != nil {
					t.Fatal(err)
				}
				ended = append(ended, half)
			}
			local := open(t, 10123, unix.SOCK_STREAM, first+50, "127.0.0.1", 7602)
			own := open(t, 10123, unix.SOCK_STREAM, first+51, "198.51.100.1", 7602)
			other := open(t, 10026, unix.SOCK_STREAM, first+52, farAddr, 53)
			stays := strings.Contains(then, "10125")
			var kept int
			if stays {
				kept = open(t, 10125, unix.SOCK_STREAM, first+53, farAddr, 53)
			}
			time.Sleep(2 * time.Second)
			u := watchUplink(t, first, first+20)
			began := time.Now()
			apply(then)
			t.Logf("the change took %v", time.Since(began))
			for n, fd := range ended {
				if _, err := read(fd, make([]byte, 16)); err != unix.ECONNABORTED {
					t.Errorf("connection %d of a route that ended: read %v, want %v", n, err, unix.ECONNABORTED)
				}
				if _, err := unix.Write(fd, []byte("network")); err == nil {
					t.Errorf("connection %d of a route that ended takes more", n)
				}
			}
			for name, c := range map[string]struct {
				fd   int
				want string
			}{"loopback": {local, "home"}, "the phone's own address": {own, "home"}, "a direct app": {other, "network"}} {
				if got, err := talk(c.fd); got != c.want {
					t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
				}
			}
			if stays {
				if got, err := talk(kept); got != "fr" {
					t.Errorf("an app whose route stays: %q %v", got, err)
				}
			}
			if n, what := u.took(); n > 0 {
				t.Errorf("%d packets went past the route that ended:%s", n, what)
			}
			for _, ip := range []string{farAddr, farAddr6} {
				for _, typ := range []int{unix.SOCK_STREAM, unix.SOCK_DGRAM} {
					if got := askFrom(t, 10123, first+60, typ, ip); got != "network" {
						t.Errorf("again, now direct, to %s: %q", ip, got)
					}
				}
			}
		})
	}
}

func TestKernelRouteEndsUnderTraffic(t *testing.T) {
	d, _ := sharedPorts(t)
	apply := func(params string) {
		t.Helper()
		if r := d.handle([]byte(`{"method":"apply","params":{` + params + `}}`)); !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	const routes = `"routes":[{"id":"pl","tcp":7102,"udp":7222}],"uids":`
	ons := []string{routes + `{"10123":{"route":"pl"}}`, routes + `{"10026":{}},"default":{"route":"pl"}`}
	offs := []string{``, routes + `{"10026":{"route":"pl"}}`, routes + `{"10026":{}},"default":{"reject":true}`}
	port, failures := 61000, map[string]int{}
	var took []time.Duration
	for round := range 60 {
		apply(ons[round%2])
		var wg sync.WaitGroup
		var mu sync.Mutex
		first := port
		var fds []int
		for n := range 8 {
			fds = append(fds, open(t, 10123, []int{unix.SOCK_STREAM, unix.SOCK_DGRAM}[n%2], port, []string{farAddr, farAddr6}[n/2%2], 7000))
			port++
		}
		u := watchUplink(t, first, port-1)
		for n, fd := range fds {
			wg.Go(func() {
				for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
					if _, err := unix.Write(fd, []byte("network")); err != nil && err != unix.EINTR && err != unix.EAGAIN {
						mu.Lock()
						failures[fmt.Sprintf("%s: %v", []string{"tcp", "udp"}[n%2], err)]++
						mu.Unlock()
						return
					}
				}
				t.Errorf("connection %d outlived its route", n)
			})
		}
		time.Sleep(5 * time.Millisecond)
		began := time.Now()
		apply(offs[round%3])
		took = append(took, time.Since(began))
		wg.Wait()
		if n, what := u.took(); n > 0 {
			t.Errorf("round %d: %d packets went past the route:%s", round, n, what)
		}
	}
	slices.Sort(took)
	t.Logf("%v, the change took %v, at most %v", failures, took[len(took)/2], took[len(took)-1])
}

func TestKernelDirectConnectionsOutliveARouteThatEnds(t *testing.T) {
	_, apply := sharedPorts(t)
	apply(sharedUIDs)
	var over atomic.Bool
	var wg sync.WaitGroup
	var asked atomic.Int64
	for n := range 4 {
		wg.Go(func() {
			for i := 0; !over.Load(); i++ {
				if got := askFrom(t, 10026, 62000+100*n+i%100, []int{unix.SOCK_STREAM, unix.SOCK_DGRAM}[n%2], []string{farAddr, farAddr6}[n/2]); got != "network" {
					t.Errorf("a direct app: %q", got)
				}
				asked.Add(1)
			}
		})
	}
	for n := range 60 {
		apply([]string{`"10026":{}`, sharedUIDs}[n%2])
	}
	over.Store(true)
	wg.Wait()
	t.Logf("%d answers", asked.Load())
}
