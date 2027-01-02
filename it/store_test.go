//go:build it && linux

package it

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/popcan-app/device/proto"
	"golang.org/x/sys/unix"
)

const playPkg = "com.beemdevelopment.aegis"

func storeOn(t *testing.T) {
	t.Helper()
	yes, no := true, false
	t.Cleanup(func() { configure(t, nil, &no) })
	configure(t, nil, &yes)
}

func selectStore(t *testing.T, mode string) {
	t.Helper()
	r, err := dev.StoreAuthSelect(ctxFor(t, 2*time.Minute), proto.StoreAuthSelect{Mode: mode})
	if err != nil || r.Action != "" || r.Status.Mode != mode {
		t.Fatalf("store.auth.select %s: %+v %v", mode, r, err)
	}
}

func cloneProfile(t *testing.T, name string, running bool) int {
	t.Helper()
	ctx := ctxFor(t, 2*time.Minute)
	p, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: name})
	if err != nil {
		t.Fatalf("profiles.ensure: %v", err)
	}
	t.Cleanup(func() { _, _ = dev.ProfilesRemove(ctxFor(t, time.Minute), proto.ProfileRef{User: p.User}) })
	if !running {
		if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: p.User}); err != nil {
			t.Fatalf("profiles.stop: %v", err)
		}
	}
	return p.User
}

func packageOf(t *testing.T, pkg string, allUsers bool) *proto.InstalledPackage {
	t.Helper()
	l, err := dev.PackagesList(ctxFor(t, time.Minute), proto.PackagesList{AllUsers: allUsers})
	if err != nil {
		t.Fatalf("packages.list: %v", err)
	}
	i := slices.IndexFunc(l.Packages, func(p proto.InstalledPackage) bool { return p.Package == pkg })
	if i < 0 {
		return nil
	}
	return &l.Packages[i]
}

func storeInstall(ctx context.Context, p proto.StoreInstall, watch func(proto.StoreProgress)) (done *proto.StoreInstalled, failed *proto.StoreFailed, err error) {
	sub := dev.Subscribe(512, "store.*")
	defer sub.Close()
	q, err := dev.StoreInstall(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case e := <-sub.C:
			switch e.Name {
			case proto.EventStoreProgress:
				if r, err := proto.DecodeEvent[proto.StoreProgress](e); err == nil && r.ID == q.ID && watch != nil {
					watch(r)
				}
			case proto.EventStoreInstalled:
				if r, err := proto.DecodeEvent[proto.StoreInstalled](e); err == nil && r.ID == q.ID {
					return &r, nil, nil
				}
			case proto.EventStoreFailed:
				if r, err := proto.DecodeEvent[proto.StoreFailed](e); err == nil && r.ID == q.ID {
					return nil, &r, nil
				}
			}
		}
	}
}

func storeFails(t *testing.T, p proto.StoreInstall, code string) proto.StoreFailed {
	t.Helper()
	done, failed, err := storeInstall(ctxFor(t, 4*time.Minute), p, nil)
	if err != nil || done != nil || failed.Code != code {
		t.Fatalf("store.install %s: %+v %+v %v, want %s", p.Package, done, failed, err, code)
	}
	return *failed
}

func cutOff(t *testing.T, silently bool) {
	t.Helper()
	c, err := nftables.New()
	if err != nil {
		t.Fatal(err)
	}
	table := &nftables.Table{Family: nftables.TableFamilyINet, Name: "popcan_it_cut"}
	c.AddTable(table)
	hook, dev := nftables.ChainHookOutput, expr.MetaKeyOIFNAME
	var verdict expr.Any = &expr.Reject{Type: unix.NFT_REJECT_ICMPX_UNREACH, Code: unix.NFT_REJECT_ICMPX_NO_ROUTE}
	if silently {
		hook, dev, verdict = nftables.ChainHookPrerouting, expr.MetaKeyIIFNAME, &expr.Verdict{Kind: expr.VerdictDrop}
	}
	ch := c.AddChain(&nftables.Chain{Name: "cut", Table: table, Type: nftables.ChainTypeFilter, Hooknum: hook, Priority: nftables.ChainPriorityRef(-340)})
	lo := make([]byte, 16)
	copy(lo, "lo")
	c.AddRule(&nftables.Rule{Table: table, Chain: ch, Exprs: []expr.Any{
		&expr.Meta{Key: dev, Register: 1},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: 1, Data: lo},
		verdict,
	}})
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.DelTable(table)
		if err := c.Flush(); err != nil {
			t.Error(err)
		}
	})
}

func storeCalls(ctx context.Context) map[string]error {
	out := map[string]error{}
	_, out["store.auth.status"] = dev.StoreAuthStatus(ctx)
	_, out["store.auth.select"] = dev.StoreAuthSelect(ctx, proto.StoreAuthSelect{Mode: proto.StoreAnonymous})
	_, out["store.search"] = dev.StoreSearch(ctx, proto.StoreSearch{Query: "notes"})
	_, out["store.details"] = dev.StoreDetails(ctx, proto.StorePackages{Packages: []string{playPkg}})
	_, out["store.reviews"] = dev.StoreReviews(ctx, proto.StoreReviews{Package: playPkg})
	_, out["store.updates"] = dev.StoreUpdates(ctx, proto.StorePackages{})
	_, out["store.install"] = dev.StoreInstall(ctx, proto.StoreInstall{Package: playPkg, VersionCode: 82, Users: []int{0}})
	_, out["store.cancel"] = dev.StoreCancel(ctx, proto.StoreInstallRef{ID: "it"})
	_, out["store.installs"] = dev.StoreInstalls(ctx)
	return out
}

func TestStoreRefusedWhileOff(t *testing.T) {
	phase(t, "")
	no := false
	configure(t, nil, &no)
	for method, err := range storeCalls(ctxFor(t, time.Minute)) {
		if !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("%s while the store is off: %v", method, err)
		}
	}
	isOff(t, storePkg)
}

func TestStoreRequests(t *testing.T) {
	phase(t, "")
	cutOff(t, false)
	storeOn(t)
	ctx := ctxFor(t, 5*time.Minute)
	selectStore(t, proto.StoreNone)
	if s, err := dev.StoreAuthStatus(ctx); err != nil || s.Mode != proto.StoreNone || s.SignIn.State != proto.SignInIdle {
		t.Fatalf("store.auth.status: %+v %v", s, err)
	}
	if _, err := dev.StoreSearch(ctx, proto.StoreSearch{Query: "notes"}); !proto.IsCode(err, proto.CodeModeRequired) {
		t.Errorf("search without a mode: %v", err)
	}
	want := proto.CodeUnsupported
	if dev.Hello().Has(proto.FeatureStorePage) {
		want = proto.CodeModeRequired
	}
	if _, err := dev.StoreReviews(ctx, proto.StoreReviews{Package: playPkg}); !proto.IsCode(err, want) {
		t.Errorf("reviews without a mode: %v, want %s", err, want)
	}
	for _, p := range []proto.StoreReviews{{Package: "../x"}, {Package: playPkg, Sort: "best"}} {
		if _, err := dev.StoreReviews(ctx, p); !proto.IsCode(err, proto.CodeBadParams) {
			t.Errorf("reviews %+v: %v", p, err)
		}
	}
	if _, err := dev.StoreAuthSelect(ctx, proto.StoreAuthSelect{Mode: proto.StoreMicroG}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("microg while microG is off: %v", err)
	}
	if _, err := dev.StoreAuthSelect(ctx, proto.StoreAuthSelect{Mode: proto.StoreManual, SignIn: true, Display: 99}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("sign in on a display that is not there: %v", err)
	}
	sha := strings.Repeat("ab", 32)
	for name, c := range map[string]struct {
		p    proto.StoreInstall
		code string
	}{
		"no version":     {proto.StoreInstall{Package: playPkg, Users: []int{0}}, proto.CodeBadParams},
		"not a package":  {proto.StoreInstall{Package: "../x", VersionCode: 1, Users: []int{0}}, proto.CodeBadParams},
		"nobody has it":  {proto.StoreInstall{Package: playPkg, VersionCode: 1}, proto.CodeBadParams},
		"not a digest":   {proto.StoreInstall{Package: playPkg, VersionCode: 1, Users: []int{0}, ExpectedSigners: []string{strings.ToUpper(sha)}}, proto.CodeBadParams},
		"no such user":   {proto.StoreInstall{Package: playPkg, VersionCode: 1, Users: []int{0, 77}}, proto.CodeNotFound},
		"the system app": {proto.StoreInstall{Package: "app.popcan.device", VersionCode: 1, Users: []int{0}}, proto.CodeBlocked},
		"microG":         {proto.StoreInstall{Package: gmsPkg, VersionCode: 1, Users: []int{0}}, proto.CodeBlocked},
	} {
		if _, err := dev.StoreInstall(ctx, c.p); !proto.IsCode(err, c.code) {
			t.Errorf("%s: %v, want %s", name, err, c.code)
		}
	}
	if _, err := dev.StoreCancel(ctx, proto.StoreInstallRef{ID: "nothing"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("cancel of nothing: %v", err)
	}
}

func TestStoreWithoutNetwork(t *testing.T) {
	phase(t, "")
	cutOff(t, false)
	storeOn(t)
	ctx := ctxFor(t, 5*time.Minute)
	selectStore(t, proto.StoreAnonymous)
	t.Cleanup(func() { selectStore(t, proto.StoreNone) })
	if _, err := dev.StoreSearch(ctx, proto.StoreSearch{Query: "notes"}); !proto.IsCode(err, proto.CodeNetwork) {
		t.Errorf("search: %v", err)
	}
	f := storeFails(t, proto.StoreInstall{ID: "it-offline", Package: playPkg, VersionCode: 82, Users: []int{0}}, proto.CodeNetwork)
	if f.Installed || packageOf(t, playPkg, true) != nil {
		t.Errorf("something was installed: %+v", f)
	}
	l, err := dev.StoreInstalls(ctx)
	i := slices.IndexFunc(l.Installs, func(s proto.StoreInstallState) bool { return s.ID == "it-offline" })
	if err != nil || i < 0 || l.Installs[i].Stage != proto.StageFailed || l.Installs[i].Code != proto.CodeNetwork {
		t.Errorf("store.installs: %+v %v", l, err)
	}
}

func TestStoreAnswersWhileItIsSwitchedOn(t *testing.T) {
	phase(t, "")
	yes, no := true, false
	t.Cleanup(func() { configure(t, nil, &no) })
	ctx := ctxFor(t, 5*time.Minute)
	for i := range 24 {
		configure(t, nil, &no)
		answer := make(chan error, 1)
		go func() {
			for {
				_, err := dev.StoreAuthSelect(ctx, proto.StoreAuthSelect{Mode: proto.StoreNone})
				if !proto.IsCode(err, proto.CodeRejected) && !proto.IsCode(err, proto.CodeAborted) {
					answer <- err
					return
				}
			}
		}()
		configure(t, nil, &yes)
		if err := <-answer; err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
}

func TestStoreCancelWithoutAnswer(t *testing.T) {
	phase(t, "")
	cutOff(t, true)
	storeOn(t)
	ctx := ctxFor(t, 3*time.Minute)
	selectStore(t, proto.StoreAnonymous)
	var asked time.Time
	_, failed, err := storeInstall(ctx, proto.StoreInstall{ID: "it-silent", Package: playPkg, VersionCode: 82, Users: []int{0}}, func(proto.StoreProgress) {
		asked = time.Now()
		if _, err := dev.StoreCancel(ctx, proto.StoreInstallRef{ID: "it-silent"}); err != nil {
			t.Errorf("store.cancel: %v", err)
		}
	})
	if err != nil || failed == nil || failed.Code != proto.CodeCancelled {
		t.Fatalf("%+v %v", failed, err)
	}
	if d := time.Since(asked); d > 5*time.Second {
		t.Errorf("the cancel took %s", d)
	}
}

func probeSays(t *testing.T, since int64, prefix string) string {
	t.Helper()
	var said string
	eventually(t, 30*time.Second, "the probe says "+prefix, func() bool {
		r, err := dev.LogsRead(ctxFor(t, 10*time.Second), proto.LogFilter{Tag: "PopcanProbe", Since: since, Max: 1000})
		if err != nil {
			return false
		}
		for _, e := range r.Entries {
			if rest, ok := strings.CutPrefix(e.Message, "PROBE "+prefix+" "); ok {
				said = rest
				return true
			}
		}
		return false
	})
	return said
}

func TestProfilePermissionDenied(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	was, err := dev.PermissionsPolicyGet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if was.Mode == proto.PolicyNone {
		was.Mode = proto.PolicyAll
	}
	was.LastPass = nil
	t.Cleanup(func() { _, _ = dev.PermissionsPolicySet(ctxFor(t, time.Minute), was) })
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-off", Mode: proto.PolicyOff})
	user := cloneProfile(t, "it-denied", true)
	link := func() {
		t.Helper()
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
			t.Fatalf("profiles.install: %v", err)
		}
	}
	link()
	uid := strconv.Itoa(user*perUser + probeUID)
	run := func() int64 {
		t.Helper()
		since := time.Now().UnixMilli()
		if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, User: user, Activity: probePkg + ".CameraActivity"}); err != nil {
			t.Fatalf("apps.launch: %v", err)
		}
		return since
	}
	since := run()
	if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{ID: "com.android.permissioncontroller:id/permission_deny_button"}, Action: "click", TimeoutMs: 25000}); err != nil {
		t.Fatalf("the deny button: %v", err)
	}
	if got := probeSays(t, since, "camera "+uid+" was answered"); got != "false" {
		t.Fatalf("after the owner's no: %q", got)
	}
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-all", Mode: proto.PolicyAll})
	link()
	if got := probeSays(t, run(), "camera "+uid+" starts with"); got != "false" {
		t.Errorf("the policy overrode the owner's no in the profile: %s", got)
	}
}

func TestPackageUsers(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	user := cloneProfile(t, "it-users", true)
	fixture := func(id string) {
		t.Helper()
		if _, err := install(ctx, filepath.Join(assets, "fixtures", "fixture.apk"), id, false); err != nil {
			t.Fatal(err)
		}
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: fixturePkg, User: user}); err != nil {
			t.Fatalf("profiles.install: %v", err)
		}
	}
	fixture("it-users-1")
	t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: fixturePkg}) })
	if p := packageOf(t, fixturePkg, true); p == nil || !slices.Equal(p.Users, []int{0, user}) {
		t.Fatalf("packages.list allUsers: %+v", p)
	}
	if p := packageOf(t, fixturePkg, false); p == nil || p.Users != nil {
		t.Fatalf("packages.list: %+v", p)
	}
	if r, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg, User: user}); err != nil || r.User != user {
		t.Fatalf("uninstall in the profile: %+v %v", r, err)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg, User: user}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("uninstall again: %v", err)
	}
	if p := packageOf(t, fixturePkg, true); p == nil || !slices.Equal(p.Users, []int{0}) {
		t.Fatalf("after the profile's uninstall: %+v", p)
	}
	fixture("it-users-2")
	uninstall(t, fixturePkg)
	if p := packageOf(t, fixturePkg, true); p != nil {
		t.Errorf("the main user's uninstall left it for %v", p.Users)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg, User: 77}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("uninstall for nobody: %v", err)
	}
}
