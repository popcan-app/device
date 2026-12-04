//go:build linux

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

var zygotePrefix string

func main() {
	server := flag.String("server", "/system/bin/pcinstr", "frida-server binary")
	listen := flag.String("listen", "/dev/socket/pcinstr/control", "unix socket path clients connect to")
	dir := flag.String("directory", "pcinstr", "frida-server's directory name under /data/local/tmp")
	flag.StringVar(&zygotePrefix, "zygote-socket", "/pcinstr-zygote-", "prefix of the abstract socket zygote's children report to")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("pcinstrd: ")
	if err := run(*server, *listen, *dir); err != nil {
		log.Fatal(err)
	}
}

func run(server, listen, dir string) error {
	name, err := abstractName()
	if err != nil {
		return err
	}
	cmd := exec.Command(server, "--listen=unix:"+name, "--directory="+dir)
	cmd.Args[0] = filepath.Base(server)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		return err
	}
	ns, err := os.Open(fmt.Sprintf("/proc/%d/ns/net", cmd.Process.Pid))
	if err != nil {
		return err
	}
	ln, err := listenPrivate(listen)
	if err != nil {
		return err
	}
	exited := make(chan error, 2)
	go func() { exited <- cmd.Wait() }()
	go forwardZygoteSockets(cmd.Process.Pid, ns)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				exited <- err
				return
			}
			go relay(c, ns, name)
		}
	}()
	err = <-exited
	if err == nil {
		err = errors.New("frida-server exited")
	}
	return err
}

func forwardZygoteSockets(pid int, ns *os.File) {
	seen := map[string]bool{}
	for start := time.Now(); ; {
		for _, name := range zygoteSockets(fmt.Sprintf("/proc/%d/net/unix", pid)) {
			if seen[name] {
				continue
			}
			ln, err := net.Listen("unix", "@"+name)
			if err != nil {
				log.Printf("zygote socket: %v", err)
				continue
			}
			seen[name] = true
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					go relay(c, ns, name)
				}
			}()
		}
		if time.Since(start) < time.Minute {
			time.Sleep(100 * time.Millisecond)
		} else {
			time.Sleep(2 * time.Second)
		}
	}
}

func zygoteSockets(table string) []string {
	b, err := os.ReadFile(table)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 8 && strings.HasPrefix(f[7], "@"+zygotePrefix) {
			out = append(out, f[7][1:])
		}
	}
	return out
}

func abstractName() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func listenPrivate(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return ln, os.Chmod(path, 0o600)
}

func relay(c net.Conn, ns *os.File, name string) {
	defer c.Close()
	var s net.Conn
	var err error
	for i := 0; i < 50; i++ {
		if s, err = dialIn(ns, name); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		log.Printf("connect to frida-server: %v", err)
		return
	}
	defer s.Close()
	done := make(chan struct{}, 2)
	pipe := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if u, ok := dst.(*net.UnixConn); ok {
			_ = u.CloseWrite()
		}
		done <- struct{}{}
	}
	go pipe(s, c)
	go pipe(c, s)
	<-done
	<-done
}

func dialIn(ns *os.File, name string) (net.Conn, error) {
	type result struct {
		c   net.Conn
		err error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		if _, _, e := syscall.RawSyscall(sysSetns, ns.Fd(), syscall.CLONE_NEWNET, 0); e != 0 {
			ch <- result{err: fmt.Errorf("setns: %w", e)}
			return
		}
		fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
		if err != nil {
			ch <- result{err: err}
			return
		}
		if err := syscall.Connect(fd, &syscall.SockaddrUnix{Name: "@" + name}); err != nil {
			syscall.Close(fd)
			ch <- result{err: err}
			return
		}
		f := os.NewFile(uintptr(fd), name)
		c, err := net.FileConn(f)
		f.Close()
		ch <- result{c, err}
	}()
	r := <-ch
	return r.c, r.err
}
