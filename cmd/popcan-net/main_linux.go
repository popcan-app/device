//go:build linux

package main

import (
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

const maxConns = 8

type linuxKernel struct{}

func (linuxKernel) apply(rs Ruleset) error {
	if err := applyTable(rs); err != nil {
		return err
	}
	_, err := ensurePolicy(rs.Policy, rs.IPv6)
	return err
}

func (linuxKernel) repair(rs Ruleset) (bool, error) {
	routed, dns, err := tablesPresent()
	if err != nil {
		return false, err
	}
	fixed := false
	if routed != rs.routed() || dns != (rs.DNS != nil) {
		if err := applyTable(rs); err != nil {
			return false, err
		}
		fixed = true
	}
	changed, err := ensurePolicy(rs.Policy, rs.IPv6)
	return fixed || changed, err
}

func (linuxKernel) flushDNS(netIDs []int) error {
	for _, n := range netIDs {
		if err := exec.Command("/system/bin/service", "call", "dnsresolver", "11", "i32", strconv.Itoa(n)).Run(); err != nil {
			return err
		}
	}
	return nil
}

func (linuxKernel) dnsReady() bool { return probeDNS() == nil }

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
	statePath := flag.String("state", "/data/vendor/popcan-net/state.json", "desired state, kept across boots")
	socket := flag.String("socket", "popcan.net", "abstract socket name")
	packages := flag.String("packages", "/data/system/packages.list", "package list naming the system app's uid")
	interval := flag.Duration("interval", 2*time.Second, "how often rules netd flushed are restored")
	guardOnly := flag.Bool("guard", false, "record the container's network, apply the app guard and exit (popcan-init, before Android)")
	masquerade := flag.String("masquerade", "", "apply IPv4 masquerade rule on outbound interface (e.g. eth0) and exit")
	masqueradeSrc := flag.String("masquerade-src", "", "optional IPv4 source CIDR for -masquerade")
	guardConfig := flag.String("guard-config", "/data/vendor/popcan-net/guard.json", "extra ports the guard protects, kept across boots")
	containerPath := flag.String("container", "/dev/.popcan-guard.json", "the container's network as recorded before Android started")
	resolvConf := flag.String("resolv", "/etc/resolv.conf", "the container runtime's resolver list")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("popcan-net: ")
	if *masquerade != "" {
		if err := applyMasquerade(*masquerade, *masqueradeSrc); err != nil {
			log.Fatalf("masquerade: %v", err)
		}
		return
	}
	if *guardOnly {
		if err := guardOnce(*containerPath, *resolvConf, *guardConfig, *statePath); err != nil {
			log.Fatalf("guard: %v", err)
		}
		return
	}

	d := &daemon{k: linuxKernel{}, path: *statePath, logf: log.Printf}
	d.caps = probe()
	log.Printf("available: redirect=%t tproxy=%t ipv6=%t dns=%t", d.caps.Redirect, d.caps.TProxy, d.caps.IPv6, d.caps.DNS)
	d.load()
	d.g = &guardian{k: linuxGuard{}, path: *guardConfig, container: loadContainer(*containerPath, *resolvConf, log.Printf), logf: log.Printf}
	if cfg, err := loadGuardConfig(*guardConfig); err != nil {
		log.Printf("guard: ignoring %s: %v", *guardConfig, err)
		d.g.cfg = GuardConfig{Ports: []int{}}
	} else {
		d.g.cfg = cfg
	}
	d.mu.Lock()
	d.g.refresh()
	d.g.sync(d.state, true)
	d.mu.Unlock()

	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@" + *socket, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	go func() {
		for range time.Tick(*interval) {
			d.reconcile()
		}
	}()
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
			list, _ := readCapped(*packages, maxPackagesList)
			if !allowedPeer(uid, list) {
				log.Printf("refused peer uid %d", uid)
				return
			}
			d.serve(c)
		}()
	}
}

func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, os.ErrInvalid
	}
	return b, nil
}
