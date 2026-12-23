//go:build linux

package main

import (
	"context"
	"flag"
	"log"
	"net"
	"strings"

	"github.com/popcan-app/device/internal/peer"
	"golang.org/x/sys/unix"
)

const maxConns = 8

func peerCred(c *net.UnixConn) (*unix.Ucred, bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return nil, false
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return nil, false
	}
	return cred, true
}

func verifiedDial(packages string) dialFunc {
	return func(ctx context.Context, socket string) (net.Conn, error) {
		c, err := dialAbstract(ctx, socket)
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		var cred *unix.Ucred
		if ok {
			cred, ok = peerCred(uc)
		}
		var chromium uint32
		var have bool
		if ok && !strings.HasPrefix(socket, webviewPrefix) {
			list, _ := peer.ReadList(packages)
			chromium, have = peer.PackageUID(list, ChromiumPackage)
		}
		if !ok || !trustedServer(socket, cred.Uid, cred.Pid, chromium, have) {
			c.Close()
			return nil, errUntrusted
		}
		return c, nil
	}
}

func main() {
	socket := flag.String("socket", "popcan.web", "abstract socket name")
	packages := flag.String("packages", peer.PackagesList, "package list naming the system app's uid")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("popcan-web: ")

	o := &ops{dexopt: androidDexopt(), dt: &devtools{dial: verifiedDial(*packages), sockets: func() ([]string, error) {
		b, err := readProcNetUnix()
		if err != nil {
			return nil, err
		}
		return devtoolsSockets(b), nil
	}}}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@" + *socket, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	slots := make(chan struct{}, maxConns)
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			log.Fatal(err)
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
			cred, ok := peerCred(c)
			if !ok {
				return
			}
			list, _ := peer.ReadList(*packages)
			if !peer.Allowed(cred.Uid, list) {
				log.Printf("refused peer uid %d", cred.Uid)
				return
			}
			o.serve(context.WithValue(context.Background(), rootPeer{}, cred.Uid == 0), c)
		}()
	}
}
