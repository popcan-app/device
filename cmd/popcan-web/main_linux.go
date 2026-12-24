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

func verifiedDial(packages string) dialFunc {
	return func(ctx context.Context, socket string) (net.Conn, error) {
		c, err := dialAbstract(ctx, socket)
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		var cred *unix.Ucred
		if ok {
			cred, ok = peer.Cred(uc)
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
			uid, ok := peer.Admit(c, *packages)
			if !ok {
				log.Printf("refused peer uid %d", int32(uid))
				return
			}
			o.serve(context.WithValue(context.Background(), rootPeer{}, uid == 0), c)
		}()
	}
}
