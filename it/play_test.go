//go:build it && linux && network

package it

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const (
	splitPkg = "com.google.android.apps.authenticator2"
	largePkg = "org.mozilla.focus"
	playCert = "c6db80a8e14e5230c1de8415ef820d13dc901d8fe33cf3acb57b6862d858a823"
)

func playStore(t *testing.T) {
	t.Helper()
	phase(t, "")
	storeOn(t)
	selectStore(t, proto.StoreAnonymous)
	eventually(t, time.Minute, "Google Play answers", func() bool {
		_, err := dev.StoreDetails(ctxFor(t, 2*time.Minute), proto.StorePackages{Packages: []string{playPkg}})
		return !proto.IsCode(err, proto.CodeNetwork)
	})
}

func offer(t *testing.T, pkg string) proto.StoreApp {
	t.Helper()
	d, err := dev.StoreDetails(ctxFor(t, 2*time.Minute), proto.StorePackages{Packages: []string{pkg}})
	if err != nil || len(d.Apps) != 1 || d.Apps[0].Package != pkg || d.Apps[0].VersionCode == 0 || len(d.Apps[0].CertSHA256) == 0 {
		t.Fatalf("store.details %s: %+v %v", pkg, d, err)
	}
	return d.Apps[0]
}

func storeInstalls(t *testing.T, p proto.StoreInstall) (proto.StoreInstalled, []string) {
	t.Helper()
	var stages []string
	done, failed, err := storeInstall(ctxFor(t, 5*time.Minute), p, func(x proto.StoreProgress) {
		if !slices.Contains(stages, x.Stage) {
			stages = append(stages, x.Stage)
		}
	})
	if err != nil || failed != nil {
		t.Fatalf("store.install %s: %+v %v", p.Package, failed, err)
	}
	return *done, stages
}

func remove(t *testing.T, pkg string) {
	t.Cleanup(func() {
		if p := packageOf(t, pkg, true); p != nil {
			for _, u := range slices.Backward(p.Users) {
				_, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: pkg, User: u})
			}
		}
	})
}

func TestPlayLookups(t *testing.T) {
	playStore(t)
	ctx := ctxFor(t, 5*time.Minute)
	f, err := dev.StoreSearch(ctx, proto.StoreSearch{Query: "wikipedia"})
	if err != nil || !slices.ContainsFunc(f.Apps, func(a proto.StoreApp) bool { return a.Package == "org.wikipedia" }) {
		t.Fatalf("store.search: %d apps, %v", len(f.Apps), err)
	}
	d, err := dev.StoreDetails(ctx, proto.StorePackages{Packages: []string{playPkg, "app.popcan.no.such.app"}})
	if err != nil || len(d.Apps) != 1 || !slices.Contains(d.Apps[0].CertSHA256, playCert) || !slices.Equal(d.Missing, []string{"app.popcan.no.such.app"}) {
		t.Fatalf("store.details: %+v %v", d, err)
	}
}

func TestPlayPage(t *testing.T) {
	playStore(t)
	ctx := ctxFor(t, 5*time.Minute)
	app := offer(t, splitPkg)
	if !dev.Hello().Has(proto.FeatureStorePage) {
		if app.Ads != nil || app.Stars != nil || app.DataSafety != nil {
			t.Errorf("an older store gave %+v", app)
		}
		if _, err := dev.StoreReviews(ctx, proto.StoreReviews{Package: splitPkg}); !proto.IsCode(err, proto.CodeUnsupported) {
			t.Errorf("reviews of an older store: %v", err)
		}
		t.Skip("the store of this image has no pages and reviews")
	}
	if app.DownloadCount == nil || *app.DownloadCount < 1 || app.Downloads == "" || app.Ads == nil || len(app.Stars) != 5 || len(app.Permissions) == 0 || app.DataSafety == nil || app.Contact == nil || app.PrivacyPolicy == "" {
		t.Errorf("the page of %s: %+v", splitPkg, app)
	}
	var seen, firsts []proto.StoreReview
	p := proto.StoreReviews{Package: splitPkg, Sort: proto.ReviewsNewest}
	for range 2 {
		r, err := dev.StoreReviews(ctx, p)
		if err != nil || r.Package != splitPkg || len(r.Reviews) == 0 || r.Next == "" {
			t.Fatalf("store.reviews: %d reviews, next %t, %v", len(r.Reviews), r.Next != "", err)
		}
		seen, firsts, p.Page = append(seen, r.Reviews...), append(firsts, r.Reviews[0]), r.Next
	}
	for _, r := range seen {
		if r.Stars < 1 || r.Stars > 5 {
			t.Errorf("%d stars", r.Stars)
		}
	}
	if firsts[0].Author == firsts[1].Author && firsts[0].Time == firsts[1].Time && firsts[0].Text == firsts[1].Text {
		t.Error("the second page repeats the first")
	}
	if r, err := dev.StoreReviews(ctx, proto.StoreReviews{Package: "app.popcan.no.such.app"}); err != nil || len(r.Reviews) != 0 || r.Next != "" {
		t.Errorf("reviews of an unknown app: %+v %v", r, err)
	}
}

func TestPlaySplits(t *testing.T) {
	playStore(t)
	remove(t, splitPkg)
	app := offer(t, splitPkg)
	storeFails(t, proto.StoreInstall{Package: splitPkg, VersionCode: app.VersionCode, Users: []int{0}, ExpectedSigners: []string{strings.Repeat("ab", 32)}}, proto.CodeSignature)
	storeFails(t, proto.StoreInstall{Package: splitPkg, VersionCode: app.VersionCode - 1, Users: []int{0}}, proto.CodeOutdated)
	if p := packageOf(t, splitPkg, true); p != nil {
		t.Fatalf("a failed install left %+v", p)
	}
	r, stages := storeInstalls(t, proto.StoreInstall{Package: splitPkg, VersionCode: app.VersionCode, Users: []int{0}, ExpectedSigners: app.CertSHA256})
	if len(r.Splits) < 2 || !slices.Equal(r.Users, []int{0}) || r.Previous != 0 {
		t.Errorf("installed: %+v", r)
	}
	for _, s := range []string{proto.StageResolving, proto.StageDownloading, proto.StageInspecting, proto.StageCommitting, proto.StageLinking} {
		if !slices.Contains(stages, s) {
			t.Errorf("no %s in %v", s, stages)
		}
	}
	p := packageOf(t, splitPkg, true)
	if p == nil || p.VersionCode != app.VersionCode || len(p.Splits) != len(r.Splits)-1 || p.Installer != vendingPkg || !slices.Equal(p.Users, []int{0}) {
		t.Fatalf("packages.list: %+v", p)
	}
	user := cloneProfile(t, "it-play-link", false)
	r, stages = storeInstalls(t, proto.StoreInstall{Package: splitPkg, VersionCode: app.VersionCode, Users: []int{user}})
	if !slices.Equal(r.Users, []int{0, user}) || slices.Contains(stages, proto.StageDownloading) {
		t.Errorf("the same version for a profile: %+v %v", r, stages)
	}
}

func TestPlayProfileOnly(t *testing.T) {
	playStore(t)
	remove(t, splitPkg)
	user := cloneProfile(t, "it-play-only", false)
	app := offer(t, splitPkg)
	r, _ := storeInstalls(t, proto.StoreInstall{Package: splitPkg, VersionCode: app.VersionCode, Users: []int{user}})
	if !slices.Equal(r.Users, []int{user}) {
		t.Errorf("installed: %+v", r)
	}
	if p := packageOf(t, splitPkg, false); p != nil {
		t.Errorf("the main user has it: %+v", p)
	}
	if p := packageOf(t, splitPkg, true); p == nil || !slices.Equal(p.Users, []int{user}) || p.Installer != vendingPkg {
		t.Errorf("packages.list allUsers: %+v", p)
	}
	ctx := ctxFor(t, 3*time.Minute)
	for name, f := range map[string]func(proto.PackageRef) error{
		"apps.permissions": func(p proto.PackageRef) error { _, err := dev.AppsPermissions(ctx, p); return err },
		"apps.permissions.set": func(p proto.PackageRef) error {
			_, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: p.Package, User: p.User, Group: "camera", Level: proto.PermissionDeny})
			return err
		},
		"apps.access": func(p proto.PackageRef) error { _, err := dev.AppsAccess(ctx, p); return err },
		"apps.icon":   func(p proto.PackageRef) error { _, err := dev.AppsIcon(ctx, p); return err },
		"apps.colors": func(p proto.PackageRef) error { _, err := dev.AppsColors(ctx, p); return err },
		"packages.export": func(p proto.PackageRef) error {
			d, err := dev.PackagesExport(ctx, p)
			if err == nil && len(d.Files) != len(r.Splits) {
				t.Errorf("packages.export: %d files of %v", len(d.Files), r.Splits)
			}
			return err
		},
		"apps.freeze": func(p proto.PackageRef) error {
			no := false
			_, err := dev.AppsFreeze(ctx, proto.AppFreeze{Package: p.Package, User: p.User, Frozen: &no})
			return err
		},
		"apps.clearCache": func(p proto.PackageRef) error { _, err := dev.AppsClearCache(ctx, p); return err },
		"apps.stop":       func(p proto.PackageRef) error { _, err := dev.AppsStop(ctx, p); return err },
	} {
		if err := f(proto.PackageRef{Package: splitPkg, User: user}); err != nil {
			t.Errorf("%s in the profile: %v", name, err)
		}
		if err := f(proto.PackageRef{Package: splitPkg}); !proto.IsCode(err, proto.CodeNotFound) {
			t.Errorf("%s for the main user: %v, want not_found", name, err)
		}
	}
	if s, err := dev.AppsSizes(ctx, proto.AppsSizes{Packages: []string{splitPkg}, User: user}); err != nil || len(s.Sizes) != 1 || s.Sizes[0].App <= 0 {
		t.Errorf("apps.sizes: %+v %v", s, err)
	}
	if s, err := dev.AppsSizes(ctx, proto.AppsSizes{Packages: []string{splitPkg}}); err != nil || len(s.Sizes) != 0 {
		t.Errorf("apps.sizes for the main user: %+v %v", s, err)
	}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: splitPkg, User: 0}); err == nil {
		t.Error("it starts for the main user")
	}
	eventually(t, 90*time.Second, "the stopped profile starts with the app", func() bool {
		_, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: splitPkg, User: user})
		return err == nil
	})
	eventually(t, 30*time.Second, "the app runs in the profile", func() bool {
		return slices.ContainsFunc(processes(t, splitPkg), func(p proto.Process) bool { return p.UID/perUser == user })
	})
	uid := processes(t, splitPkg)[0].UID
	t.Cleanup(func() { keepFromAgents(t) })
	keepFromAgents(t, splitPkg)
	if l, err := dev.LogsRead(ctx, proto.LogFilter{UID: &uid}); err != nil || len(l.Entries) == 0 {
		t.Fatalf("the owner reads no logs of the profile's app: %v", err)
	}
	if l, err := dev.LogsRead(proto.AsAgent(ctx), proto.LogFilter{UID: &uid}); err != nil || len(l.Entries) != 0 {
		t.Errorf("an agent reads %d lines of a kept app that only a profile has: %v", len(l.Entries), err)
	}
}

func TestPlayGrant(t *testing.T) {
	playStore(t)
	remove(t, playPkg)
	ctx := ctxFor(t, 5*time.Minute)
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-grant", Mode: proto.PolicyAll})
	user := cloneProfile(t, "it-play-grant", false)
	app := offer(t, playPkg)
	camera := func() string {
		t.Helper()
		p, err := dev.AppsPermissions(ctx, proto.PackageRef{Package: playPkg})
		if err != nil {
			t.Fatal(err)
		}
		return level(p, "camera")
	}
	for _, grant := range []bool{false, true} {
		first := !grant
		storeInstalls(t, proto.StoreInstall{Package: playPkg, VersionCode: app.VersionCode, Users: []int{user}, Grant: &first})
		r, _ := storeInstalls(t, proto.StoreInstall{Package: playPkg, VersionCode: app.VersionCode, Users: []int{0}, Grant: &grant})
		if r.Previous != 0 || !slices.Equal(r.Users, []int{0, user}) {
			t.Errorf("linked to the main user: %+v", r)
		}
		time.Sleep(3 * time.Second)
		if got := camera(); (got == proto.PermissionUse) != grant {
			t.Errorf("grant %v after an install with grant %v: camera is %q", grant, first, got)
		}
		uninstall(t, playPkg)
	}
}

func TestPlayUpdate(t *testing.T) {
	playStore(t)
	remove(t, playPkg)
	ctx := ctxFor(t, 5*time.Minute)
	old, err := install(ctx, filepath.Join(assets, "older.apk"), "it-older", false)
	if err != nil {
		t.Fatal(err)
	}
	user := cloneProfile(t, "it-play-update", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: playPkg, User: user}); err != nil {
		t.Fatal(err)
	}
	u, err := dev.StoreUpdates(ctx, proto.StorePackages{})
	i := slices.IndexFunc(u.Updates, func(x proto.StoreUpdate) bool { return x.Package == playPkg })
	if err != nil || i < 0 || !u.Updates[i].SignerMatch || u.Updates[i].Installed.VersionCode != old.VersionCode || !slices.Equal(u.Updates[i].Users, []int{0, user}) {
		t.Fatalf("store.updates: %+v %v", u, err)
	}
	r, _ := storeInstalls(t, proto.StoreInstall{Package: playPkg, VersionCode: u.Updates[i].VersionCode})
	if r.Previous != old.VersionCode || !slices.Equal(r.Users, []int{0, user}) {
		t.Errorf("updated: %+v", r)
	}
	if u, err := dev.StoreUpdates(ctx, proto.StorePackages{Packages: []string{playPkg}}); err != nil || len(u.Updates) != 0 || u.Checked != 1 {
		t.Errorf("store.updates after it: %+v %v", u, err)
	}
}

func TestPlayOtherSigner(t *testing.T) {
	playStore(t)
	remove(t, playPkg)
	ctx := ctxFor(t, 5*time.Minute)
	eventually(t, 2*time.Minute, "the removed profile of the test before lets go of the newer version", func() bool {
		_, err := install(ctx, filepath.Join(assets, "fixtures", "fixture-play-name.apk"), "it-play-name", false)
		if err != nil && !strings.HasSuffix(err.Error(), "downgrade") {
			t.Fatal(err)
		}
		return err == nil
	})
	u, err := dev.StoreUpdates(ctx, proto.StorePackages{Packages: []string{playPkg}})
	if err != nil || len(u.Updates) != 1 || u.Updates[0].SignerMatch {
		t.Fatalf("store.updates: %+v %v", u, err)
	}
	storeFails(t, proto.StoreInstall{Package: playPkg, VersionCode: u.Updates[0].VersionCode}, proto.CodeSignature)
	if p := packageOf(t, playPkg, true); p == nil || p.VersionCode != 1 {
		t.Errorf("the installed app changed: %+v", p)
	}
}

func TestPlayStopped(t *testing.T) {
	playStore(t)
	remove(t, largePkg)
	app := offer(t, largePkg)
	ctx := ctxFor(t, 5*time.Minute)
	req := proto.StoreInstall{ID: "it-stopped", Package: largePkg, VersionCode: app.VersionCode, Users: []int{0}}
	asked := false
	_, failed, err := storeInstall(ctx, req, func(p proto.StoreProgress) {
		if p.Bytes > 0 && !asked {
			asked = true
			if _, err := dev.StoreCancel(ctx, proto.StoreInstallRef{ID: req.ID}); err != nil {
				t.Errorf("store.cancel: %v", err)
			}
		}
	})
	if err != nil || failed == nil || failed.Code != proto.CodeCancelled {
		t.Fatalf("cancelled: %+v %v", failed, err)
	}
	asked = false
	req.ID = "it-off"
	_, failed, err = storeInstall(ctx, req, func(p proto.StoreProgress) {
		if p.Bytes > 0 && !asked {
			asked = true
			no := false
			configure(t, nil, &no)
		}
	})
	if err != nil || failed == nil || failed.Code != proto.CodeRejected {
		t.Fatalf("switched off: %+v %v", failed, err)
	}
	isOff(t, storePkg)
	if p := packageOf(t, largePkg, true); p != nil {
		t.Errorf("installed all the same: %+v", p)
	}
}

func TestPlaySignInPage(t *testing.T) {
	phase(t, "")
	storeOn(t)
	selectStore(t, proto.StoreNone)
	ctx := ctxFor(t, 3*time.Minute)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	r, err := dev.StoreAuthSelect(ctx, proto.StoreAuthSelect{Mode: proto.StoreManual, SignIn: true, Display: d.ID})
	if err != nil || r.Action != proto.StoreActionSignIn || r.Display == nil || *r.Display != d.ID || r.Status.Mode != proto.StoreNone {
		t.Fatalf("store.auth.select manual: %+v %v", r, err)
	}
	eventually(t, 30*time.Second, "the sign-in page on the display", func() bool {
		l, err := dev.TasksList(ctx, proto.TasksList{})
		return err == nil && slices.ContainsFunc(l.Tasks, func(x proto.Task) bool { return x.Display == d.ID && x.Package == storePkg })
	})
	if s, err := dev.StoreAuthStatus(ctx); err != nil || s.SignIn.State != proto.SignInOpen {
		t.Errorf("while the page is open: %+v %v", s, err)
	}
	selectStore(t, proto.StoreNone)
	if s, err := dev.StoreAuthStatus(ctx); err != nil || s.Mode != proto.StoreNone || s.SignIn.State == proto.SignInOpen {
		t.Errorf("after signing out: %+v %v", s, err)
	}
}
