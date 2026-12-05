//go:build linux

package main

import (
	"context"
	"flag"
	"log"
	"net"

	"github.com/popcan-app/device/internal/peer"
	"golang.org/x/sys/unix"
)

const maxConns = 8

func peerUID(c *net.UnixConn) (uint32, bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, false
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return 0, false
	}
	return cred.Uid, true
}

func main() {
	socket := flag.String("socket", "popcan.web", "abstract socket name")
	packages := flag.String("packages", peer.PackagesList, "package list naming the system app's uid")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("popcan-web: ")

	o := &ops{dt: &devtools{dial: dialAbstract, sockets: func() ([]string, error) {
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
			uid, ok := peerUID(c)
			if !ok {
				return
			}
			list, _ := peer.ReadList(*packages)
			if !peer.Allowed(uid, list) {
				log.Printf("refused peer uid %d", uid)
				return
			}
			o.serve(context.Background(), c)
		}()
	}
}
