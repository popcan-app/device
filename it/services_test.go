//go:build it && linux

package it

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/popcan-app/device/proto"
)

const (
	gmsPkg     = "com.google.android.gms"
	vendingPkg = "com.android.vending"
	storePkg   = "app.popcan.store"
	googleCert = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
	perUser    = 100000
)

var bundled = []string{gmsPkg, vendingPkg, storePkg}

func sentTable() (*nftables.Table, *nftables.Set) {
	t := &nftables.Table{Family: nftables.TableFamilyINet, Name: "popcan_it"}
	return t, &nftables.Set{Table: t, Name: "sent", KeyType: nftables.TypeUID, KeyByteOrder: binaryutil.NativeEndian, Dynamic: true, Counter: true}
}

func countSent() error {
	c, err := nftables.New()
	if err != nil {
		return err
	}
	t, set := sentTable()
	c.AddTable(t)
	if err := c.AddSet(set, nil); err != nil {
		return err
	}
	ch := c.AddChain(&nftables.Chain{Name: "out", Table: t, Type: nftables.ChainTypeFilter, Hooknum: nftables.ChainHookOutput, Priority: nftables.ChainPriorityRef(-350)})
	lo := make([]byte, 16)
	copy(lo, "lo")
	c.AddRule(&nftables.Rule{Table: t, Chain: ch, Exprs: []expr.Any{
		&expr.Meta{Key: expr.MetaKeyOIFNAME, Register: 1},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: lo},
		&expr.Meta{Key: expr.MetaKeySKUID, Register: 1},
		&expr.Dynset{SrcRegKey: 1, SetName: set.Name, SetID: set.ID, Operation: uint32(0), Exprs: []expr.Any{&expr.Counter{}}},
	}})
	return c.Flush()
}

func sentBy(t *testing.T, uid int) uint64 {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatal(err)
	}
	_, set := sentTable()
	els, err := c.GetSetElements(set)
	if err != nil {
		t.Fatalf("no packet counter since boot: %v", err)
	}
	var n uint64
	for _, e := range els {
		if int(binaryutil.NativeEndian.Uint32(e.Key))%perUser == uid%perUser && e.Counter != nil {
			n += e.Counter.Packets
		}
	}
	return n
}

func bundledPackages(t *testing.T) map[string]proto.InstalledPackage {
	t.Helper()
	l, err := dev.PackagesList(ctxFor(t, time.Minute), proto.PackagesList{ThirdParty: proto.Bool(false)})
	if err != nil {
		t.Fatalf("packages.list: %v", err)
	}
	out := map[string]proto.InstalledPackage{}
	for _, p := range l.Packages {
		if slices.Contains(bundled, p.Package) {
			out[p.Package] = p
		}
	}
	if len(out) != len(bundled) {
		t.Fatalf("the image has %d of %v", len(out), bundled)
	}
	return out
}

func processes(t *testing.T, pkg string) []proto.Process {
	t.Helper()
	r, err := dev.AppsRunning(ctxFor(t, time.Minute), proto.AppsRunning{Package: pkg})
	if err != nil {
		t.Fatalf("apps.running: %v", err)
	}
	return r.Processes
}

func seenCert(t *testing.T, pkg string) string {
	t.Helper()
	since := time.Now().UnixMilli()
	probe(t, 0, url.Values{"signatures": {pkg}})
	line := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE signatures "+pkg+" ") }, 30*time.Second)
	m := regexp.MustCompile(`signatures=([0-9a-f]{64}) signingInfo=([0-9a-f]{64})`).FindStringSubmatch(line)
	if m == nil || m[1] != m[2] {
		t.Fatalf("probe: %s", line)
	}
	return m[1]
}

func configure(t *testing.T, microg, store *bool) proto.ServicesState {
	t.Helper()
	s, err := dev.ServicesConfigure(ctxFor(t, 2*time.Minute), proto.ServicesConfigure{MicroG: microg, Store: store})
	if err != nil {
		t.Fatalf("services.configure: %v", err)
	}
	return s
}

func isOff(t *testing.T, pkgs ...string) {
	t.Helper()
	all := bundledPackages(t)
	for _, pkg := range pkgs {
		if all[pkg].Enabled {
			t.Errorf("%s is enabled", pkg)
		}
		if p := processes(t, pkg); len(p) != 0 {
			t.Errorf("%s runs: %+v", pkg, p)
		}
		if pkg != storePkg {
			if got := seenCert(t, pkg); got == googleCert {
				t.Errorf("another app sees Google's certificate for %s", pkg)
			}
		}
	}
}

func sentNothing(t *testing.T, pkgs ...string) {
	t.Helper()
	probeNet(t, []string{"tcp:" + farPeer + ":" + fmt.Sprint(farPort)})
	if sentBy(t, probeUID) == 0 {
		t.Fatal("the counter missed the probe's packets")
	}
	for _, pkg := range pkgs {
		uid, err := uidOf(ctxFor(t, 30*time.Second), pkg)
		if err != nil {
			t.Fatal(err)
		}
		if n := sentBy(t, uid); n != 0 {
			t.Errorf("%s (uid %d) sent %d packets", pkg, uid, n)
		}
	}
}

func TestServicesOffOnFirstBoot(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if err := dev.Hello().Require(proto.FeatureServices, proto.FeatureGoogleAccounts); err != nil {
		t.Fatal(err)
	}
	if s, err := dev.ServicesState(ctx); err != nil || s.MicroG || s.Store || s.Push != "off" || len(s.Versions) != len(bundled) {
		t.Fatalf("services.state %+v: %v", s, err)
	}
	prof, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: "it-services"})
	if err != nil {
		t.Fatalf("profiles.ensure: %v", err)
	}
	t.Cleanup(func() {
		_, _ = dev.ProfilesRemove(ctxFor(t, time.Minute), proto.ProfileRef{User: prof.User})
	})
	if _, err := dev.DeviceGcm(ctx, proto.GCMSet{Mode: "synthetic"}); err != nil {
		t.Fatalf("device.gcm: %v", err)
	}
	if s, err := dev.ServicesState(ctx); err != nil || s.Push != "off" {
		t.Fatalf("device.gcm must not switch push on while microG is off: %+v %v", s, err)
	}
	for _, pkg := range bundled {
		if _, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: pkg, Enabled: true}); !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("apps.enabled.set %s: %v", pkg, err)
		}
	}
	if _, err := dev.AccountsGoogleAdd(ctx, proto.GoogleAccountAdd{}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("accounts.google.add while microG is off: %v", err)
	}
	isOff(t, bundled...)
	sentNothing(t, bundled...)
}

func TestServicesSwitch(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 10*time.Minute)
	yes, no := true, false
	t.Cleanup(func() { configure(t, &no, &no) })
	sub := dev.Subscribe(16, proto.EventServicesChanged)
	defer sub.Close()
	if _, err := dev.DeviceGcm(ctx, proto.GCMSet{Mode: "synthetic"}); err != nil {
		t.Fatalf("device.gcm: %v", err)
	}
	for range 2 {
		if s := configure(t, &yes, nil); !s.MicroG || s.Store || s.Push != "synthetic" {
			t.Fatalf("microg on: %+v", s)
		}
	}
	all := bundledPackages(t)
	for _, pkg := range []string{gmsPkg, vendingPkg} {
		if !all[pkg].Enabled {
			t.Errorf("%s is not enabled", pkg)
		}
		if got := seenCert(t, pkg); got != googleCert {
			t.Errorf("another app sees %s for %s", got, pkg)
		}
		if a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: pkg}); err != nil || a.Battery != proto.BatteryUnrestricted {
			t.Errorf("battery of %s: %+v %v", pkg, a.Battery, err)
		}
	}
	isOff(t, storePkg)
	if a := seenCert(t, probePkg); a == googleCert || a == fakeCertSHA(t) {
		t.Error("the probe got an override with microG's")
	}

	if l, err := dev.AccountsGoogleList(ctx); err != nil || len(l.Accounts) != 0 {
		t.Fatalf("accounts.google.list: %d accounts, %v", len(l.Accounts), err)
	}
	if _, err := dev.AccountsGoogleRemove(ctx, proto.GoogleAccount{Email: "nobody@example.com"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("accounts.google.remove: %v", err)
	}
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	in, err := dev.AccountsGoogleAdd(ctx, proto.GoogleAccountAdd{Display: d.ID})
	if err != nil || in.Display != d.ID || !strings.HasPrefix(in.Component, gmsPkg+"/") {
		t.Fatalf("accounts.google.add %+v: %v", in, err)
	}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: "microG Services", Package: gmsPkg, Display: &d.ID}, TimeoutMs: 30000}); err != nil {
		t.Fatalf("microG's sign-in screen: %v", err)
	}
	if len(processes(t, gmsPkg)) == 0 {
		t.Error("microG has no process behind its screen")
	}

	for range 2 {
		if s := configure(t, &no, nil); s.MicroG || s.Push != "off" {
			t.Fatalf("microg off: %+v", s)
		}
	}
	isOff(t, gmsPkg, vendingPkg)
	gms, err := uidOf(ctx, gmsPkg)
	if err != nil {
		t.Fatal(err)
	}
	before := sentBy(t, gms)
	time.Sleep(20 * time.Second)
	if n := sentBy(t, gms) - before; n != 0 {
		t.Errorf("microG sent %d packets after it was switched off", n)
	}
	if s := configure(t, nil, &yes); s.MicroG || !s.Store || !bundledPackages(t)[storePkg].Enabled {
		t.Fatalf("store on: %+v", s)
	}
	if s := configure(t, nil, &no); s.Store {
		t.Fatalf("store off: %+v", s)
	}
	isOff(t, bundled...)
	events := 0
	for len(sub.C) > 0 {
		<-sub.C
		events++
	}
	if events != 4 {
		t.Errorf("%d services.changed events for 4 changes", events)
	}
}

func TestServicesOffWhileAProfileGoes(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	yes, no := true, false
	if _, err := dev.DeviceGcm(ctx, proto.GCMSet{Mode: "synthetic"}); err != nil {
		t.Fatalf("device.gcm: %v", err)
	}
	t.Cleanup(func() { configure(t, &no, &no) })
	configure(t, &yes, nil)
	var users []int
	for _, name := range []string{"it-gone-1", "it-gone-2", "it-gone-3", "it-gone-4"} {
		prof, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: name})
		if err != nil {
			t.Fatalf("profiles.ensure: %v", err)
		}
		users = append(users, prof.User)
		for !slices.ContainsFunc(processes(t, gmsPkg), func(p proto.Process) bool { return p.UID/perUser == prof.User }) {
			if ctx.Err() != nil {
				t.Fatal("microG never started in the profile")
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	for _, user := range users {
		if _, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: user}); err != nil {
			t.Fatalf("profiles.remove: %v", err)
		}
	}
	removed := time.Now()
	configure(t, &no, nil)
	isOff(t, bundled...)
	for {
		all := processes(t, "")
		gone := true
		for _, p := range all {
			if slices.ContainsFunc(p.Packages, func(pkg string) bool { return slices.Contains(bundled, pkg) }) {
				t.Fatalf("%v of user %d runs again after it was switched off", p.Packages, p.UID/perUser)
			}
			gone = gone && !slices.Contains(users, p.UID/perUser)
		}
		if gone {
			break
		}
		if time.Since(removed) > 30*time.Second {
			t.Fatal("the removed profiles still run after 30 seconds")
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("the removed profiles stopped within %v", time.Since(removed).Round(time.Millisecond))
}

func TestRestartServicesStayOff(t *testing.T) {
	phase(t, "restart")
	if s, err := dev.ServicesState(ctxFor(t, time.Minute)); err != nil || s.MicroG || s.Store || s.Push != "off" {
		t.Fatalf("services.state after a restart %+v: %v", s, err)
	}
	isOff(t, bundled...)
	sentNothing(t, bundled...)
	if _, err := dev.DeviceGcm(ctxFor(t, time.Minute), proto.GCMSet{Mode: "synthetic"}); err != nil {
		t.Fatalf("device.gcm: %v", err)
	}
	yes := true
	if s := configure(t, &yes, &yes); !s.MicroG || !s.Store {
		t.Fatalf("services on: %+v", s)
	}
}

func TestAgainServicesStayOn(t *testing.T) {
	phase(t, "again")
	if s, err := dev.ServicesState(ctxFor(t, time.Minute)); err != nil || !s.MicroG || !s.Store || s.Push != "synthetic" {
		t.Fatalf("services.state after a restart %+v: %v", s, err)
	}
	for pkg, p := range bundledPackages(t) {
		if !p.Enabled {
			t.Errorf("%s is off after a restart", pkg)
		}
	}
	for _, pkg := range []string{gmsPkg, vendingPkg} {
		if got := seenCert(t, pkg); got != googleCert {
			t.Errorf("another app sees %s for %s", got, pkg)
		}
	}
	no := false
	configure(t, &no, &no)
	isOff(t, bundled...)
}
