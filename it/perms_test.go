//go:build it && linux

package it

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const permsPkg = fixturePkg + ".perms"

func permsFixture(t *testing.T, ctx context.Context, v string, grant bool) {
	t.Helper()
	if _, err := install(ctx, filepath.Join(assets, "fixtures", "fixture-perms-"+v+".apk"), "it-perms-"+v, grant); err != nil {
		t.Fatalf("install perms %s: %v", v, err)
	}
}

func permsLevels(t *testing.T, ctx context.Context) map[string]proto.PermissionLevel {
	t.Helper()
	p, err := dev.AppsPermissions(ctx, proto.PackageRef{Package: permsPkg})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]proto.PermissionLevel{}
	for _, l := range p.Permissions {
		out[l.Group] = l
	}
	return out
}

func wantLevels(t *testing.T, ctx context.Context, what string, want map[string]string) {
	t.Helper()
	var got map[string]proto.PermissionLevel
	for range 20 {
		got = permsLevels(t, ctx)
		ok := true
		for g, lv := range want {
			ok = ok && got[g].Level == lv
		}
		if ok {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("%s: %+v, want %v", what, got, want)
}

func setPolicy(t *testing.T, ctx context.Context, p proto.PermissionPolicy) {
	t.Helper()
	got, err := dev.PermissionsPolicySet(ctx, p)
	if err != nil || got.Version != p.Version || got.Mode != p.Mode {
		t.Fatalf("permissions.policy.set %+v: %+v %v", p, got, err)
	}
}

func TestPermissionPolicy(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if !dev.Hello().Has(proto.FeaturePermissionPolicy) {
		t.Fatal("no permissionPolicy feature")
	}
	if p, err := dev.PermissionsPolicyGet(ctx); err != nil || p.Mode != proto.PolicyAll {
		t.Fatalf("default policy %+v %v", p, err)
	}
	_, _ = dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg})

	permsFixture(t, ctx, "v1", true)
	got := permsLevels(t, ctx)
	if got["camera"].Level != proto.PermissionUse || got["camera"].Origin != proto.OriginPopcan || got["contacts"].Level != proto.PermissionAllow {
		t.Fatalf("installed: %+v", got)
	}
	a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: permsPkg})
	if err != nil || !a.ExactAlarmRequested || !a.ExactAlarm || a.Hibernation {
		t.Fatalf("special access after install %+v %v", a, err)
	}

	setLevel := func(group, lv string) {
		t.Helper()
		p, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: permsPkg, Group: group, Level: lv})
		if err != nil {
			t.Fatalf("apps.permissions.set %s %s: %v", group, lv, err)
		}
		for _, l := range p.Permissions {
			if l.Group == group && lv != proto.PermissionDefault && (l.Level != lv || l.Origin != proto.OriginOwner) {
				t.Fatalf("after set %s %s: %+v", group, lv, l)
			}
		}
	}
	setLevel("camera", proto.PermissionDeny)
	if p, err := dev.PermissionsPolicyGet(ctx); err != nil || p.Apps[permsPkg]["camera"] != proto.PermissionDeny {
		t.Fatalf("the owner's choice is not in the policy: %+v %v", p, err)
	}

	permsFixture(t, ctx, "v2", true)
	wantLevels(t, ctx, "update with a new permission", map[string]string{"camera": proto.PermissionDeny, "mic": proto.PermissionUse, "contacts": proto.PermissionAllow})
	if permsLevels(t, ctx)["mic"].Origin != proto.OriginPopcan {
		t.Fatal("the new permission was not granted by the policy")
	}

	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg}); err != nil {
		t.Fatal(err)
	}
	permsFixture(t, ctx, "v1", true)
	wantLevels(t, ctx, "reinstall keeps the owner's deny", map[string]string{"camera": proto.PermissionDeny, "contacts": proto.PermissionAllow})

	setLevel("camera", proto.PermissionDefault)
	got = permsLevels(t, ctx)
	if got["camera"].Level != proto.PermissionUse || got["camera"].Origin != proto.OriginPopcan {
		t.Fatalf("back to default: %+v", got["camera"])
	}

	t.Cleanup(func() {
		if t.Failed() {
			_, _ = dev.PermissionsPolicySet(ctxFor(t, time.Minute), proto.PermissionPolicy{Mode: proto.PolicyAll, Apps: map[string]map[string]string{}})
		}
	})
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-off", Mode: proto.PolicyOff})
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg}); err != nil {
		t.Fatal(err)
	}
	permsFixture(t, ctx, "v1", true)
	got = permsLevels(t, ctx)
	if got["camera"].Level != proto.PermissionAsk || got["contacts"].Level != proto.PermissionAsk {
		t.Fatalf("mode off granted: %+v", got)
	}
	if a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: permsPkg}); err != nil || a.ExactAlarm {
		t.Fatalf("mode off allowed exact alarms: %+v %v", a, err)
	}

	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-all", Mode: proto.PolicyAll, Exclude: []string{"contacts"}})
	wantLevels(t, ctx, "reconciled after the policy changed", map[string]string{"camera": proto.PermissionUse, "contacts": proto.PermissionAsk})

	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg}); err != nil {
		t.Fatal(err)
	}
	permsFixture(t, ctx, "v1", false)
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-held", Mode: proto.PolicyAll})
	time.Sleep(3 * time.Second)
	wantLevels(t, ctx, "grant:false stays without grants", map[string]string{"camera": proto.PermissionAsk, "contacts": proto.PermissionAsk})

	permsFixture(t, ctx, "v1", true)
	setLevel("camera", proto.PermissionDeny)
	wantLevels(t, ctx, "left for the restart", map[string]string{"camera": proto.PermissionDeny, "contacts": proto.PermissionAllow})
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-restart", Mode: proto.PolicyAll})
}

func TestRestartPermissionPolicy(t *testing.T) {
	phase(t, "restart")
	ctx := ctxFor(t, 3*time.Minute)
	t.Cleanup(func() {
		c := ctxFor(t, time.Minute)
		_, _ = dev.PackagesUninstall(c, proto.Uninstall{Package: permsPkg})
		_, _ = dev.PermissionsPolicySet(c, proto.PermissionPolicy{Version: "", Mode: proto.PolicyAll, Apps: map[string]map[string]string{}})
	})
	p, err := dev.PermissionsPolicyGet(ctx)
	if err != nil || p.Version != "it-restart" || p.Apps[permsPkg]["camera"] != proto.PermissionDeny {
		t.Fatalf("policy after restart %+v %v", p, err)
	}
	wantLevels(t, ctx, "after restart", map[string]string{"camera": proto.PermissionDeny, "contacts": proto.PermissionAllow})
	sub := dev.Subscribe(64, proto.EventPermissionsReconciled)
	defer sub.Close()
	setPolicy(t, ctx, p)
	select {
	case e := <-sub.C:
		r, _ := proto.DecodeEvent[proto.PermissionsReconciled](e)
		t.Fatalf("a second pass changed something: %+v", r)
	case <-time.After(10 * time.Second):
	}
}
