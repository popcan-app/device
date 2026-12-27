//go:build linux

package main

import (
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/device/internal/peer"
)

const (
	maxConns   = 8
	cutTimeout = "/proc/sys/net/netfilter/nf_conntrack_tcp_timeout_close"
)

// The kernel's answers take over the mark of what they answer, and it reports
// each group it has joined in a packet of its own.
var answerSettings = map[string]string{
	"/proc/sys/net/ipv4/fwmark_reflect":              "1",
	"/proc/sys/net/ipv6/fwmark_reflect":              "1",
	"/proc/sys/net/ipv4/tcp_fwmark_accept":           "1",
	"/proc/sys/net/ipv4/conf/all/force_igmp_version": "2",
	"/proc/sys/net/ipv6/conf/all/force_mld_version":  "1",
}

type linuxKernel struct{}

func (linuxKernel) apply(rs Ruleset) error {
	if !rs.empty() {
		if err := setAnswers(); err != nil {
			log.Printf("answers of the kernel: %v", err)
		}
	}
	if err := applyTable(rs); err != nil {
		return err
	}
	if !rs.empty() {
		if err := forgetCut(); err != nil {
			log.Printf("connections that were cut: %v", err)
		}
	}
	_, err := ensurePolicy(rs.Policy, rs.IPv6)
	return err
}

func setAnswers() error {
	var errs []error
	for path, want := range answerSettings {
		if err := setting(path, want); !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func setting(path, want string) error {
	b, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(b)) == want {
		return err
	}
	return os.WriteFile(path, []byte(want), 0)
}

// Linux keeps the entry of a connection that was cut for 10 s, and the next
// one from its port may be taken for a part of it.
func forgetCut() error { return setting(cutTimeout, "0") }

func (linuxKernel) repair(rs Ruleset) (bool, error) {
	there, err := tablesPresent()
	if err != nil {
		return false, err
	}
	if !rs.empty() {
		_ = setAnswers()
	}
	fixed := false
	if there.routed != rs.routed() || there.dns != (rs.DNS != nil) || !there.kept && !rs.empty() {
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

func main() {
	runtime.LockOSThread()
	statePath := flag.String("state", "/data/vendor/popcan-net/state.json", "desired state, kept across boots")
	socket := flag.String("socket", "popcan.net", "abstract socket name")
	fetch := flag.String("fetch", "popcan.fetch", "abstract socket name for the downloads provider")
	resolver := flag.String("resolver", "/dev/socket/dnsproxyd", "netd's resolver socket")
	packages := flag.String("packages", peer.PackagesList, "package list naming the system app's uid")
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
	log.SetOutput(io.MultiWriter(&d.log, os.Stderr, androidLog(logdSocket)))
	d.caps = probe()
	log.Printf("available: redirect=%t tproxy=%t ipv6=%t dns=%t owners=%t zones=%t led=%t timeout=%t", d.caps.Redirect, d.caps.TProxy, d.caps.IPv6, d.caps.DNS, d.caps.Owners, d.caps.Zones, d.caps.Led, d.caps.Timeout)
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
	asks, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@" + *fetch, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	f := &fetcher{packages: *packages, resolver: *resolver, awake: keepAwake, steered: d.steered, logf: log.Printf}
	go func() { log.Fatal(f.listen(asks)) }()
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
			if uid, ok := peer.Admit(c, *packages); !ok {
				log.Printf("refused peer uid %d", int32(uid))
				return
			}
			d.serve(c)
		}()
	}
}
