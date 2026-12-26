//go:build linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/popcan-app/device/internal/peer"
	"golang.org/x/sys/unix"
)

const (
	maxAsks       = 128
	askTimeout    = 5 * time.Second
	lookupTimeout = 40 * time.Second
)

// fetcher opens sockets and looks up names for the downloads provider with the
// uid of the app a download is for, so that every rule about the app holds for
// its downloads: the kernel, Android and a listener see the app as the owner.
type fetcher struct {
	packages string
	resolver string
	awake    func(pkg string, user uint32) error
	steered  func(uid uint32) bool
	logf     func(format string, a ...any)
}

func keepAwake(pkg string, user uint32) error {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	return exec.CommandContext(ctx, "/system/bin/cmd", "deviceidle", "tempwhitelist", "-u", strconv.FormatUint(uint64(user), 10),
		"-d", strconv.FormatInt(awakeFor.Milliseconds(), 10), pkg).Run()
}

// asApp runs f on a thread of its own with uid as effective uid. The thread is
// never unlocked, so it ends with f and nothing else runs with that uid.
func asApp(uid uint32, f func() (int, error)) (int, error) {
	type result struct {
		fd  int
		err error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		same := ^uintptr(0)
		if _, _, e := unix.RawSyscall(unix.SYS_SETRESUID, same, uintptr(uid), same); e != 0 {
			done <- result{-1, e}
			return
		}
		fd, err := f()
		done <- result{fd, err}
	}()
	r := <-done
	return r.fd, r.err
}

func appSocket(uid uint32) (int, error) {
	return asApp(uid, func() (int, error) {
		fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if errors.Is(err, unix.EAFNOSUPPORT) {
			return unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		}
		if err != nil {
			return -1, err
		}
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0); err != nil {
			unix.Close(fd)
			return -1, err
		}
		return fd, nil
	})
}

func (f *fetcher) lookup(a fetchAsk) ([]string, error) {
	if ip, err := netip.ParseAddr(a.Host); err == nil {
		return []string{ip.WithZone("").String()}, nil
	}
	fd, err := asApp(a.UID, func() (int, error) {
		fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return -1, err
		}
		if err := unix.Connect(fd, &unix.SockaddrUnix{Name: f.resolver}); err != nil {
			unix.Close(fd)
			return -1, err
		}
		return fd, nil
	})
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), f.resolver)
	defer file.Close()
	c, err := net.FileConn(file)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(lookupTimeout))
	return askResolver(c, a.Net, a.Host)
}

func (f *fetcher) reply(c *net.UnixConn, ans answer, fd int) error {
	b, err := json.Marshal(ans)
	if err != nil {
		return err
	}
	var rights []byte
	if fd >= 0 {
		rights = unix.UnixRights(fd)
	}
	_ = c.SetWriteDeadline(time.Now().Add(askTimeout))
	_, _, err = c.WriteMsgUnix(append(b, '\n'), rights, nil)
	return err
}

// serve answers one ask and keeps the app awake until the provider closes the
// connection, which it does with the download's.
func (f *fetcher) serve(c *net.UnixConn) {
	cred, ok := peer.Cred(c)
	if !ok {
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(askTimeout))
	line, err := bufio.NewReader(io.LimitReader(c, maxAsk)).ReadBytes('\n')
	if err != nil {
		return
	}
	a, err := decodeAsk(line)
	var pkg string
	if err == nil {
		list, _ := peer.ReadList(f.packages)
		pkg, err = asker(cred.Uid, a, list)
	}
	if err != nil {
		f.logf("fetch: %v", err)
		_ = f.reply(c, answer{Error: err.Error()}, -1)
		return
	}
	user := a.UID / perUserRange
	wake := func() {
		if pkg == "" {
			return
		}
		if err := f.awake(pkg, user); err != nil {
			f.logf("fetch: keep uid %d awake: %v", a.UID, err)
		}
	}
	wake()
	if a.Host != "" {
		addrs, err := f.lookup(a)
		ans := answer{OK: err == nil, Addresses: addrs, Steered: f.steered(a.UID)}
		if err != nil {
			ans.Error = err.Error()
		}
		_ = f.reply(c, ans, -1)
		return
	}
	fd, err := appSocket(a.UID)
	if err != nil {
		_ = f.reply(c, answer{Error: err.Error()}, -1)
		return
	}
	err = f.reply(c, answer{OK: true, Steered: f.steered(a.UID)}, fd)
	unix.Close(fd)
	if err != nil {
		return
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		_ = c.SetReadDeadline(time.Time{})
		_, _ = io.Copy(io.Discard, c)
	}()
	t := time.NewTicker(awakeEvery)
	defer t.Stop()
	for {
		select {
		case <-gone:
			return
		case <-t.C:
			wake()
		}
	}
}

func (f *fetcher) listen(ln *net.UnixListener) error {
	slots := make(chan struct{}, maxAsks)
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			defer c.Close()
			f.serve(c)
		}()
	}
}
