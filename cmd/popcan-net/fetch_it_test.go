//go:build it && linux

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fetchAs is the downloads provider: a client under its uid that sends one ask
// and hands the socket it gets to the test.
func fetchAs(t *testing.T, path string, uid uint32, line string) (answer, int, *net.UnixConn) {
	t.Helper()
	fd, err := asApp(uid, func() (int, error) {
		fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err != nil {
			return -1, err
		}
		return fd, unix.Connect(fd, &unix.SockaddrUnix{Name: path})
	})
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "client")
	defer f.Close()
	nc, err := net.FileConn(f)
	if err != nil {
		t.Fatal(err)
	}
	c := nc.(*net.UnixConn)
	if _, err := c.Write([]byte(line + "\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, oob := make([]byte, 4096), make([]byte, 64)
	n, oobn, _, _, err := c.ReadMsgUnix(b, oob)
	if err != nil {
		t.Fatal(err)
	}
	var a answer
	if err := json.Unmarshal(b[:n], &a); err != nil {
		t.Fatalf("%q: %v", b[:n], err)
	}
	got := -1
	if msgs, _ := unix.ParseSocketControlMessage(oob[:oobn]); len(msgs) == 1 {
		fds, err := unix.ParseUnixRights(&msgs[0])
		if err != nil || len(fds) != 1 {
			t.Fatalf("%v %v", fds, err)
		}
		got = fds[0]
	}
	return a, got, c
}

func reachFar(fd int) error {
	for _, o := range []int{unix.SO_RCVTIMEO, unix.SO_SNDTIMEO} {
		_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, o, &unix.Timeval{Sec: 1})
	}
	to := &unix.SockaddrInet6{Port: 7000, Addr: [16]byte{10: 0xff, 11: 0xff, 12: 198, 13: 51, 14: 100, 15: 2}}
	return connect(fd, to)
}

func TestKernelDownloads(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mount("bpf", dir, "bpf", 0, ""); err != nil {
		t.Fatalf("mount bpffs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(dir, 0) })
	fakeTagMap(t, dir)
	bin := copyExecutable(t)
	farNet(t, bin)
	k := linuxKernel{}
	d := &daemon{k: k, caps: probe(), path: t.TempDir() + "/state.json", logf: t.Logf}
	t.Cleanup(func() { _ = k.apply(Ruleset{}) })

	open := filepath.Dir(bin)
	path, resolver, list := filepath.Join(open, "fetch"), filepath.Join(open, "resolver"), filepath.Join(open, "packages")
	if err := os.WriteFile(list, []byte(packages+"com.example.other 10026 0 /x default 3003\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	listen := func(path string) *net.UnixListener {
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		if err := os.Chmod(path, 0o666); err != nil {
			t.Fatal(err)
		}
		return ln
	}
	askers := make(chan uint32, 1)
	rln := listen(resolver)
	go func() {
		for {
			c, err := rln.AcceptUnix()
			if err != nil {
				return
			}
			raw, _ := c.SyscallConn()
			_ = raw.Control(func(fd uintptr) {
				if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
					askers <- cred.Uid
				}
			})
			_, _ = bufio.NewReader(c).ReadString(0)
			four, _ := sockaddrs()
			_, _ = c.Write(resolverAnswer(four))
			c.Close()
		}
	}()
	var woken atomic.Int32
	f := &fetcher{packages: list, resolver: resolver, steered: d.steered, logf: t.Logf, awake: func(pkg string, user uint32) error {
		woken.Add(1)
		if !strings.HasPrefix(pkg, "com.example.") {
			t.Errorf("%s kept awake for user %d", pkg, user)
		}
		return nil
	}}
	ln := listen(path)
	go func() { _ = f.listen(ln) }()

	tcpPL := acceptOne(t, 7102)
	const provider, routed, other, far = 10023, 10123, 10026, farAddr + ":7000"
	apply := func(state string) {
		t.Helper()
		r := d.handle([]byte(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102,"udp":7222},{"id":"down","tcp":7199,"udp":7299}],"senders":[10023],` + state + `}}`))
		if !strings.Contains(string(r), `"applied":true`) {
			t.Fatalf("apply: %s", r)
		}
	}
	otherRouted := false
	download := func(uid uint32) (int, error) {
		t.Helper()
		b, _ := json.Marshal(fetchAsk{UID: uid})
		a, fd, c := fetchAs(t, path, uid/perUserRange*perUserRange+provider, string(b))
		t.Cleanup(func() { c.Close() })
		if !a.OK || fd < 0 {
			t.Fatalf("no socket for uid %d: %+v", uid, a)
		}
		if want := uid%perUserRange == routed || uid == other && otherRouted; a.Steered != want {
			t.Errorf("uid %d is steered: %t, want %t", uid, a.Steered, want)
		}
		t.Cleanup(func() { unix.Close(fd) })
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil || st.Uid != uid {
			t.Fatalf("the socket for uid %d is of uid %d: %v", uid, st.Uid, err)
		}
		return fd, reachFar(fd)
	}

	apply(`"uids":{"10123":{"route":"pl"},"1010123":{"route":"pl"}}`)
	if _, err := download(other); err != nil {
		t.Errorf("a download of a direct app: %v", err)
	}
	expectNone(t, tcpPL, "a download of a direct app")
	for _, uid := range []uint32{routed, 1010123} {
		if _, err := download(uid); err != nil {
			t.Errorf("a download of the app %d on a route: %v", uid, err)
		}
		expect(t, tcpPL, far)
	}
	if _, err := download(1000); err != nil {
		t.Errorf("a download of Android's own: %v", err)
	}
	expectNone(t, tcpPL, "a download of Android's own")
	if out := runAs(t, bin, provider, "tcp", far); out == "ok" {
		t.Error("the provider's own socket left")
	}
	if a, fd, c := fetchAs(t, path, routed, `{"uid":10026}`); a.OK || fd >= 0 {
		t.Error("an app got a socket of another app")
	} else {
		c.Close()
	}

	a, _, c := fetchAs(t, path, provider, `{"uid":10123,"net":100,"host":"example.com"}`)
	c.Close()
	if !a.OK || len(a.Addresses) != 1 || a.Addresses[0] != "192.0.2.7" {
		t.Errorf("lookup: %+v", a)
	}
	if got := <-askers; got != routed {
		t.Errorf("the resolver was asked by uid %d", got)
	}
	if woken.Load() == 0 {
		t.Error("nobody kept the app awake")
	}

	fd, err := download(other)
	if err != nil {
		t.Fatal(err)
	}
	apply(`"uids":{"10123":{"route":"pl"},"10026":{"route":"down"}}`)
	otherRouted = true
	if _, err := read(fd, make([]byte, 16)); !errors.Is(err, unix.ECONNABORTED) && !errors.Is(err, unix.ECONNRESET) {
		t.Errorf("a running download of an app that got a route: %v", err)
	}
	if _, err := download(other); err == nil {
		t.Error("a download left while the route's listener is away")
	}
	apply(`"default":{"reject":true},"uids":{"10023":{},"10123":{"route":"pl"}}`)
	if _, err := download(other); err == nil {
		t.Error("a download of an app nobody listed left")
	}
	apply(`"default":{"route":"pl"},"uids":{"10023":{"route":"pl"},"10026":{}}`)
	otherRouted = false
	if _, err := download(other); err != nil {
		t.Errorf("a download of a direct app beside a default route: %v", err)
	}
	expectNone(t, tcpPL, "a download of a direct app")
}
