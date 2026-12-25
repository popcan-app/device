//go:build it && linux

package it

import (
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

// A profile started again before Android ends its apps was never stopped: Android calls the stop off.
func stopWithApp(ctx context.Context, t *testing.T, user int) time.Duration {
	t.Helper()
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, User: user}); err != nil {
		t.Fatalf("apps.launch: %v", err)
	}
	eventually(t, 30*time.Second, "the probe of the profile runs", func() bool {
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg, User: &user})
		return err == nil && len(r.Processes) > 0
	})
	start := time.Now()
	if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: user}); err != nil {
		t.Fatalf("profiles.stop: %v", err)
	}
	for {
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg, User: &user})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Processes) == 0 {
			break
		}
		if time.Since(start) > 2*time.Minute {
			t.Fatalf("the probe of user %d still runs", user)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return time.Since(start)
}

func TestProfileStops(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	user := cloneProfile(t, "it-stop", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	for round := range 2 {
		took := stopWithApp(ctx, t, user).Round(time.Millisecond)
		t.Logf("round %d: stopped in %v", round, took)
		if took > 8*time.Second {
			t.Errorf("the profile took %v to stop", took)
		}
		start := time.Now()
		if p, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{User: user}); err != nil || !p.Running {
			t.Fatalf("starting the profile again: %+v %v", p, err)
		}
		t.Logf("round %d: started again in %v", round, time.Since(start).Round(time.Millisecond))
	}
}

func keepPolicy(t *testing.T) {
	t.Helper()
	was, err := dev.PermissionsPolicyGet(ctxFor(t, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if was.Mode == proto.PolicyNone {
		was.Mode = proto.PolicyAll
	}
	was.LastPass = nil
	t.Cleanup(func() { _, _ = dev.PermissionsPolicySet(ctxFor(t, time.Minute), was) })
}

func probeIn(t *testing.T, user int, params url.Values, says string) string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	params.Set("id", "u"+strconv.Itoa(user)+strconv.FormatInt(time.Now().UnixNano(), 36))
	r, err := dev.DisplayLaunch(ctxFor(t, time.Minute), proto.DisplayLaunch{Package: probePkg, User: user, URI: "popcanprobe://run?" + params.Encode()})
	if err != nil || r.User != user || !strings.HasPrefix(r.Component, probePkg+"/") {
		t.Fatalf("display.launch with a uri for user %d: %+v %v", user, r, err)
	}
	return probeSays(t, since, says+" "+params.Get("id"))
}

func TestProfileAppPermissions(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 8*time.Minute)
	if err := dev.Hello().Require(proto.FeatureAppUsers, proto.FeatureAppFrozen); err != nil {
		t.Fatal(err)
	}
	keepPolicy(t)
	a, b := cloneProfile(t, "it-perm-a", true), cloneProfile(t, "it-perm-b", true)
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-users", Mode: proto.PolicyOff, Users: map[int]proto.UserChoices{}})
	link := func(user int) {
		t.Helper()
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
			t.Fatalf("profiles.install: %v", err)
		}
	}
	link(a)
	link(b)
	levels := func(group string) (out [3]string) {
		t.Helper()
		for i, user := range []int{0, a, b} {
			p, err := dev.AppsPermissions(ctx, proto.PackageRef{Package: probePkg, User: user})
			if err != nil || p.User != user {
				t.Fatalf("apps.permissions of user %d: %+v %v", user, p, err)
			}
			out[i] = level(p, group)
		}
		return out
	}
	set := func(user int, group, lv string) {
		t.Helper()
		p, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: probePkg, User: user, Group: group, Level: lv})
		if err != nil || p.User != user || lv != proto.PermissionDefault && level(p, group) != lv {
			t.Fatalf("apps.permissions.set %s %s for %d: %+v %v", group, lv, user, p, err)
		}
	}
	main := levels("camera")[0]
	for _, step := range []struct {
		user int
		lv   string
		want [3]string
	}{
		{a, proto.PermissionUse, [3]string{main, proto.PermissionUse, proto.PermissionAsk}},
		{b, proto.PermissionDeny, [3]string{main, proto.PermissionUse, proto.PermissionDeny}},
	} {
		set(step.user, "camera", step.lv)
		if got := levels("camera"); got != step.want {
			t.Fatalf("camera of the main user and both profiles after %d %s: %v, want %v", step.user, step.lv, got, step.want)
		}
	}
	set(0, "sms", proto.PermissionDeny)
	if got := levels("sms"); got != [3]string{proto.PermissionDeny, proto.PermissionAsk, proto.PermissionAsk} {
		t.Errorf("the main user's no reached a profile: %v", got)
	}
	set(0, "sms", proto.PermissionAllow)
	for user, want := range map[int]string{a: "CAMERA=1", b: "CAMERA=0"} {
		if got := probeIn(t, user, url.Values{"perms": {"CAMERA"}}, "perms"); !strings.Contains(got, want) {
			t.Errorf("user %d sees %q, want %s", user, got, want)
		}
	}
	p, err := dev.PermissionsPolicyGet(ctx)
	if err != nil || p.Users[a].Apps[probePkg]["camera"] != proto.PermissionUse || p.Users[b].Apps[probePkg]["camera"] != proto.PermissionDeny {
		t.Fatalf("choices in the policy: %+v %v", p.Users, err)
	}

	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-old-server", Mode: proto.PolicyAll})
	link(a)
	link(b)
	if got := levels("camera"); got[1] != proto.PermissionUse || got[2] != proto.PermissionDeny {
		t.Errorf("after a policy of a server that sends no users: %v", got)
	}
	if got := levels("sms"); got[1] != proto.PermissionAllow || got[2] != proto.PermissionAllow {
		t.Errorf("the policy's own grants in the profiles: %v", got)
	}

	if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: a}); err != nil {
		t.Fatal(err)
	}
	set(a, "mic", proto.PermissionDeny)
	if l, err := dev.ProfilesList(ctx); err != nil || slices.ContainsFunc(l.Profiles, func(p proto.Profile) bool { return p.User == a && p.Running }) {
		t.Errorf("a setting started the stopped profile: %+v %v", l, err)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: probePkg, User: a}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.AppsPermissions(ctx, proto.PackageRef{Package: probePkg, User: a}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("apps.permissions of an app the profile has no more: %v", err)
	}
	link(a)
	if c, m := levels("camera")[1], levels("mic")[1]; c != proto.PermissionUse || m != proto.PermissionDeny {
		t.Errorf("installed again: camera %s, mic %s", c, m)
	}

	if _, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: a}); err != nil {
		t.Fatal(err)
	}
	if p, err := dev.PermissionsPolicyGet(ctx); err != nil || len(p.Users) != 1 || p.Users[b].Apps == nil {
		t.Errorf("choices of a removed profile stay: %+v %v", p.Users, err)
	}
	set(b, "camera", proto.PermissionDefault)
	if got := levels2(t, b, "camera"); got.Level != proto.PermissionUse || got.Origin != proto.OriginPopcan {
		t.Errorf("back to the policy: %+v", got)
	}
}

func levels2(t *testing.T, user int, group string) proto.PermissionLevel {
	t.Helper()
	p, err := dev.AppsPermissions(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg, User: user})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Permissions, func(l proto.PermissionLevel) bool { return l.Group == group })
	if i < 0 {
		t.Fatalf("no %s in %+v", group, p)
	}
	return p.Permissions[i]
}

func TestProfileAppSettings(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 8*time.Minute)
	keepPolicy(t)
	user := cloneProfile(t, "it-settings", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	copied, own := proto.PackageRef{Package: probePkg, User: user}, proto.PackageRef{Package: probePkg}
	yes, no := true, false

	before, err := dev.AppsAccess(ctx, own)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		set   proto.AppAccessSet
		check func(proto.AppAccess) bool
	}{
		{proto.AppAccessSet{Battery: proto.BatteryRestricted}, func(a proto.AppAccess) bool { return a.Battery == proto.BatteryRestricted }},
		{proto.AppAccessSet{BackgroundData: &no, Overlay: &yes, InstallUnknown: &yes, AllFiles: &yes, Hibernation: &no}, func(a proto.AppAccess) bool {
			return !a.BackgroundData && a.Overlay && a.InstallUnknown && a.AllFiles && !a.Hibernation
		}},
		{proto.AppAccessSet{Links: &yes}, func(a proto.AppAccess) bool {
			return a.Links && slices.Equal(a.SelectedDomains, []string{"links.popcan.test"})
		}},
		{proto.AppAccessSet{OpenLinks: &no}, func(a proto.AppAccess) bool { return !a.OpenLinks }},
	} {
		c.set.Package, c.set.User = probePkg, user
		if got, err := dev.AppsAccessSet(ctx, c.set); err != nil || got.User != user || !c.check(got) {
			t.Errorf("access.set %+v: %+v %v", c.set, got, err)
		}
		if got, err := dev.AppsAccess(ctx, copied); err != nil || !c.check(got) {
			t.Errorf("access after %+v: %+v %v", c.set, got, err)
		}
	}
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: probePkg, User: user, Battery: proto.BatteryUnrestricted}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("unrestricted battery for one user: %v", err)
	}
	after, err := dev.AppsAccess(ctx, own)
	if err != nil || after.Battery != before.Battery || after.BackgroundData != before.BackgroundData || after.Overlay != before.Overlay ||
		after.InstallUnknown != before.InstallUnknown || after.AllFiles != before.AllFiles || after.Hibernation != before.Hibernation || after.OpenLinks != before.OpenLinks || after.Links != before.Links {
		t.Errorf("the main user's access changed from %+v to %+v: %v", before, after, err)
	}

	size := func(user int) proto.AppSize {
		t.Helper()
		s, err := dev.AppsSizes(ctx, proto.AppsSizes{Packages: []string{probePkg, "app.popcan.missing"}, User: user})
		if err != nil || s.User != user || len(s.Sizes) != 1 {
			t.Fatalf("apps.sizes of %d: %+v %v", user, s, err)
		}
		return s.Sizes[0]
	}
	mine, empty := size(0), size(user)
	if got := probeIn(t, user, url.Values{"write": {"4194304"}}, "write"); got != "done" {
		t.Fatalf("write in the profile: %q", got)
	}
	full := size(user)
	if full.Data-empty.Data < 3<<20 || full.Cache-empty.Cache < 3<<20 || full.App <= 0 {
		t.Errorf("sizes in the profile %+v, before %+v", full, empty)
	}

	frozen := func(user int) (n, of int) {
		t.Helper()
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg, User: &user})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Processes {
			if p.Frozen {
				n++
			}
		}
		return n, len(r.Processes)
	}
	probe(t, 0, url.Values{})
	eventually(t, 30*time.Second, "the probe runs for both", func() bool {
		_, one := frozen(0)
		_, two := frozen(user)
		return one > 0 && two > 0
	})
	for _, on := range []bool{true, false} {
		if _, err := dev.AppsFreeze(ctx, proto.AppFreeze{Package: probePkg, User: user, Frozen: &on}); err != nil {
			t.Fatalf("apps.freeze %t: %v", on, err)
		}
		if n, of := frozen(user); of == 0 || on && n != of || !on && n != 0 {
			t.Errorf("after freeze %t: %d of %d frozen", on, n, of)
		}
		if n, _ := frozen(0); n != 0 {
			t.Errorf("after freeze %t in the profile: %d frozen for the main user", on, n)
		}
	}
	if _, err := dev.AppsStop(ctx, copied); err != nil {
		t.Fatal(err)
	}
	eventually(t, 10*time.Second, "only the copy stops", func() bool {
		_, one := frozen(0)
		_, two := frozen(user)
		return one > 0 && two == 0
	})
	if _, err := dev.AppsClearCache(ctx, copied); err != nil {
		t.Fatalf("apps.clearCache: %v", err)
	}
	if s := size(user); s.Cache > 1<<20 || s.Data < 3<<20 {
		t.Errorf("after clearCache %+v", s)
	}
	if _, err := dev.AppsClearData(ctx, copied); err != nil {
		t.Fatalf("apps.clearData: %v", err)
	}
	if s := size(user); s.Data > 1<<20 {
		t.Errorf("after clearData %+v", s)
	}
	if s := size(0); s.Data < mine.Data-(1<<20) {
		t.Errorf("the main user's data went from %+v to %+v", mine, s)
	}

	if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: user}); err != nil {
		t.Fatal(err)
	}
	listed := func(user int) bool {
		t.Helper()
		l, err := dev.AppsList(ctx, proto.AppsList{User: user})
		if err != nil || l.User != user {
			t.Fatalf("apps.list of %d: %+v %v", user, l, err)
		}
		return slices.ContainsFunc(l.Apps, func(a proto.App) bool { return a.Package == probePkg && a.Label != "" })
	}
	if !listed(user) {
		t.Error("the copy is not in apps.list of its stopped profile")
	}
	one, err1 := dev.AppsIcon(ctx, own)
	two, err2 := dev.AppsIcon(ctx, copied)
	if err1 != nil || err2 != nil || two.User != user || len(one.PNG) == 0 || len(two.PNG) == 0 || one.User != 0 {
		t.Errorf("icons of %d and %d bytes: %v %v", len(one.PNG), len(two.PNG), err1, err2)
	}
	if c, err := dev.AppsColors(ctx, copied); err != nil || c.User != user {
		t.Errorf("apps.colors: %+v %v", c, err)
	}
	if e, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: probePkg, User: user}); err != nil || e.Enabled || e.User != user {
		t.Fatalf("disable the copy: %+v %v", e, err)
	}
	if p := packageOf(t, probePkg, true); p == nil || !p.Enabled || !slices.Equal(p.DisabledUsers, []int{user}) {
		t.Errorf("packages.list: %+v", p)
	}
	if listed(user) || !listed(0) {
		t.Error("apps.list after disabling the copy")
	}
	if e, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: probePkg, User: user, Enabled: true}); err != nil || !e.Enabled {
		t.Fatalf("enable the copy: %+v %v", e, err)
	}
	if p := packageOf(t, probePkg, true); p == nil || p.DisabledUsers != nil || !listed(user) {
		t.Errorf("packages.list after enabling: %+v", p)
	}
	if d, err := dev.PackagesExport(ctx, copied); err != nil || d.Package != probePkg || len(d.Files) == 0 {
		t.Errorf("packages.export: %+v %v", d, err)
	}

	for name, f := range map[string]func(proto.PackageRef) error{
		"apps.permissions": func(p proto.PackageRef) error { _, err := dev.AppsPermissions(ctx, p); return err },
		"apps.access":      func(p proto.PackageRef) error { _, err := dev.AppsAccess(ctx, p); return err },
		"apps.icon":        func(p proto.PackageRef) error { _, err := dev.AppsIcon(ctx, p); return err },
		"apps.colors":      func(p proto.PackageRef) error { _, err := dev.AppsColors(ctx, p); return err },
		"packages.export":  func(p proto.PackageRef) error { _, err := dev.PackagesExport(ctx, p); return err },
		"export":           func(p proto.PackageRef) error { _, err := dev.ExportPackage(ctx, p); return err },
		"apps.clearData":   func(p proto.PackageRef) error { _, err := dev.AppsClearData(ctx, p); return err },
	} {
		for _, p := range []proto.PackageRef{{Package: probePkg, User: 77}, {Package: "app.popcan.missing", User: user}} {
			if err := f(p); !proto.IsCode(err, proto.CodeNotFound) {
				t.Errorf("%s %+v: %v, want not_found", name, p, err)
			}
		}
	}
	if _, err := dev.AppsSizes(ctx, proto.AppsSizes{User: 77}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("apps.sizes of nobody: %v", err)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	if r, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Package: probePkg, User: user, URI: "popcanprobe://run"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("a uri of an app the profile lacks opened %+v %v", r, err)
	}
}

func TestProfileAppsOwnState(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	user := cloneProfile(t, "it-own", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Package: probePkg, User: user, URI: "popcanprobe://run"}); err != nil {
		t.Fatal(err)
	}
	running := func(user int) bool {
		t.Helper()
		l, err := dev.AppsList(ctx, proto.AppsList{User: user})
		if err != nil {
			t.Fatalf("apps.list of %d: %v", user, err)
		}
		i := slices.IndexFunc(l.Apps, func(a proto.App) bool { return a.Package == probePkg })
		return i >= 0 && l.Apps[i].Running
	}
	eventually(t, 30*time.Second, "the copy runs", func() bool { return running(user) })
	if running(0) {
		t.Error("apps.list of the main user marks the app running while only the profile's copy runs")
	}
	if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: user}); err != nil {
		t.Fatal(err)
	}
	if s, err := dev.AppsSizes(ctx, proto.AppsSizes{Packages: []string{probePkg}, User: user}); err != nil || len(s.Sizes) != 1 {
		t.Errorf("apps.sizes of a stopped profile: %+v %v", s, err)
	}
	if a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: probePkg, User: user}); err != nil || a.User != user {
		t.Errorf("apps.access of a stopped profile: %+v %v", a, err)
	}
}

func TestProfileUninstallForgets(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	keepPolicy(t)
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-forget-all", Mode: proto.PolicyAll})
	user := cloneProfile(t, "it-forget", true)
	link := func() {
		t.Helper()
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
			t.Fatalf("profiles.install: %v", err)
		}
	}
	link()
	if got := levels2(t, user, "camera"); got.Origin != proto.OriginPopcan {
		t.Fatalf("camera after the policy's grant: %+v", got)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-forget-off", Mode: proto.PolicyOff})
	link()
	since := time.Now().UnixMilli()
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, User: user, Activity: probePkg + ".CameraActivity"}); err != nil {
		t.Fatalf("apps.launch: %v", err)
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{ID: "com.android.permissioncontroller:id/permission_allow_one_time_button"}, Action: "click", TimeoutMs: 25000}); err != nil {
		t.Fatalf("the one-time button: %v", err)
	}
	if got := probeSays(t, since, "camera "+strconv.Itoa(user*perUser+probeUID)+" was answered"); got != "true" {
		t.Fatalf("after the user's one-time yes: %q", got)
	}
	if got := levels2(t, user, "camera"); got.Origin == proto.OriginPopcan || got.Level != proto.PermissionAsk {
		t.Errorf("a one-time grant by the user after a reinstall: %+v", got)
	}
	link()
	if got := levels2(t, user, "camera"); got.Level != proto.PermissionAsk {
		t.Errorf("the user's one-time grant after a pass: %+v", got)
	}
}
