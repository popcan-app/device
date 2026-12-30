//go:build it && linux

package it

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/vishvananda/netlink"
)

const probePkg = "app.popcan.probe"

var (
	dev      *proto.Client
	assets   string
	probeUID int
	launches atomic.Int64
)

func TestMain(m *testing.M) {
	if addr := os.Getenv("IT_PEER_LISTEN"); addr != "" {
		peer(addr)
		return
	}
	if os.Getenv("IT_PHASE") == "count" {
		if err := countSent(); err != nil {
			fmt.Fprintln(os.Stderr, "it: count:", err)
			os.Exit(1)
		}
		return
	}
	assets = os.Getenv("IT_ASSETS")
	if assets == "" {
		fmt.Println("it: run through make it (IT_ASSETS unset)")
		return
	}
	boot := 3 * time.Minute
	if d, err := time.ParseDuration(os.Getenv("IT_BOOT_TIMEOUT")); err == nil {
		boot = d
		pageTimeout = max(pageTimeout, d/10)
	}
	ctx, cancel := context.WithTimeout(context.Background(), boot)
	c, err := dialDevice(ctx)
	if err == nil {
		dev = c
		err = setup(ctx)
	}
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "it: setup:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = dev.Close()
	os.Exit(code)
}

func dialDevice(ctx context.Context) (*proto.Client, error) {
	for {
		c, err := proto.Dial(ctx, proto.AbstractDialer{}, proto.Options{Conns: 4})
		if err == nil {
			return c, c.WaitReady(ctx)
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Second):
		}
	}
}

func setup(ctx context.Context) error {
	if _, err := dev.NetReset(ctx); err != nil {
		return fmt.Errorf("net.reset: %w", err)
	}
	if uid, err := uidOf(ctx, probePkg); err == nil {
		probeUID = uid
		return nil
	}
	if _, err := install(ctx, filepath.Join(assets, "probe.apk"), "it-probe", true); err != nil {
		return fmt.Errorf("probe: %w", err)
	}
	uid, err := uidOf(ctx, probePkg)
	probeUID = uid
	return err
}

func phase(t *testing.T, want string) {
	t.Helper()
	if os.Getenv("IT_PHASE") != want {
		t.Skipf("phase %q only", want)
	}
}

// byHand asks scripts/it-host.sh for what only root in the phone can do.
func byHand(t *testing.T, what string, arg any) {
	t.Helper()
	f, err := os.OpenFile("/hand/ask", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s %v\n", what, arg); err != nil {
		t.Fatal(err)
	}
}

func ctxFor(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func uidOf(ctx context.Context, pkg string) (int, error) {
	u, err := dev.NetUids(ctx)
	if err != nil {
		return 0, err
	}
	for _, x := range u.UIDs {
		for _, p := range x.Packages {
			if p == pkg {
				return x.UID, nil
			}
		}
	}
	return 0, fmt.Errorf("%s: no uid", pkg)
}

func upload(ctx context.Context, path, id string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := dev.Upload(ctx, proto.UploadHeader{ID: id, Name: filepath.Base(path), Size: st.Size()}, f); err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	return nil
}

func install(ctx context.Context, path, id string, grant bool) (proto.PackagesInstalled, error) {
	if err := upload(ctx, path, id); err != nil {
		return proto.PackagesInstalled{}, err
	}
	return installUploads(ctx, proto.InstallRequest{Upload: id, Grant: &grant})
}

func installUploads(ctx context.Context, req proto.InstallRequest) (proto.PackagesInstalled, error) {
	sub := dev.Subscribe(64, "packages.*")
	defer sub.Close()
	q, err := dev.PackagesInstall(ctx, req)
	if err != nil {
		return proto.PackagesInstalled{}, fmt.Errorf("install: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return proto.PackagesInstalled{}, ctx.Err()
		case e, ok := <-sub.C:
			if !ok {
				return proto.PackagesInstalled{}, fmt.Errorf("events closed")
			}
			switch e.Name {
			case proto.EventPackagesInstalled:
				r, err := proto.DecodeEvent[proto.PackagesInstalled](e)
				if err == nil && r.ID == q.ID {
					return r, nil
				}
			case proto.EventPackagesFailed:
				r, err := proto.DecodeEvent[proto.PackagesFailed](e)
				if err == nil && r.ID == q.ID {
					return proto.PackagesInstalled{}, fmt.Errorf("install failed: %s", r.Code)
				}
			}
		}
	}
}

func abiSplit() string {
	if runtime.GOARCH == "amd64" {
		return "config.x86_64"
	}
	return "config.arm64_v8a"
}

func probe(t *testing.T, display int, params url.Values) string {
	t.Helper()
	id := strconv.FormatInt(time.Now().UnixNano()+launches.Add(1), 36)
	params.Set("id", id)
	_, err := dev.DisplayLaunch(ctxFor(t, time.Minute), proto.DisplayLaunch{
		Display: display, Package: probePkg, URI: "popcanprobe://run?" + params.Encode(),
	})
	if err != nil {
		t.Fatalf("display.launch probe: %v", err)
	}
	return id
}

func probeLog(t *testing.T, since int64, match func(string) bool, timeout time.Duration) string {
	t.Helper()
	ctx := ctxFor(t, timeout)
	for {
		r, err := dev.LogsRead(ctx, proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: since, Max: 1000})
		if err == nil {
			for _, e := range r.Entries {
				if match(e.Message) {
					return e.Message
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no matching probe log line")
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func probeNet(t *testing.T, targets []string) map[string]string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"net": {strings.Join(targets, ",")}})
	prefix := "PROBE net " + id + " "
	probeLog(t, since, func(s string) bool { return s == prefix+"done" }, time.Duration(len(targets)*4+20)*time.Second)
	r, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: since, Max: 1000})
	if err != nil {
		t.Fatalf("logs.read: %v", err)
	}
	out := map[string]string{}
	for _, e := range r.Entries {
		if rest, ok := strings.CutPrefix(e.Message, prefix); ok {
			if target, result, ok := strings.Cut(rest, " "); ok {
				out[target] = result
			}
		}
	}
	return out
}

func addFar() error {
	lo, err := netlink.LinkByName("lo")
	if err != nil {
		return err
	}
	return netlink.AddrReplace(lo, &netlink.Addr{IPNet: &net.IPNet{IP: net.ParseIP(farPeer).To4(), Mask: net.CIDRMask(32, 32)}})
}

func farSink() {
	l, err := net.Listen("tcp", ":"+strconv.Itoa(farPort))
	if err != nil {
		return
	}
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(time.Minute))
			_, _ = io.Copy(io.Discard, c)
		}()
	}
}

func peer(addr string) {
	if err := addFar(); err != nil {
		fmt.Fprintln(os.Stderr, "peer:", err)
	}
	go farSink()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "peer:", err)
		os.Exit(1)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = c.Write([]byte("peer\n"))
		}()
	}
}

func localAddrs(t *testing.T) []string {
	t.Helper()
	ifs, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, i := range ifs {
		if !strings.HasPrefix(i.Name, "eth") {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}
