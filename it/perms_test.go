//go:build it && linux

package it

import (
	"archive/tar"
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func wantAccess(t *testing.T, ctx context.Context, what string, ok func(proto.AppAccess) bool) {
	t.Helper()
	var a proto.AppAccess
	var err error
	for range 20 {
		if a, err = dev.AppsAccess(ctx, proto.PackageRef{Package: permsPkg}); err == nil && ok(a) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("%s: %+v %v", what, a, err)
}

func clearPolicy(ctx context.Context) {
	_, _ = dev.PermissionsPolicySet(ctx, proto.PermissionPolicy{Mode: proto.PolicyAll, Apps: map[string]map[string]string{}, Access: map[string]proto.AccessChoice{}})
}

func installFromProbe(t *testing.T, ctx context.Context, apk string) {
	t.Helper()
	b, err := os.ReadFile(apk)
	if err != nil {
		t.Fatal(err)
	}
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	for _, d := range []string{"data/", "data/files/"} {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d, Mode: 0o771})
	}
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "data/files/other.apk", Mode: 0o600, Size: int64(len(b))})
	_, _ = tw.Write(b)
	_ = tw.Close()
	if _, err := dev.ImportAppData(ctx, proto.AppDataImport{Package: probePkg, Size: int64(tb.Len()), Parts: []string{"data"}}, &tb); err != nil {
		t.Fatalf("import into the probe: %v", err)
	}
	yes := true
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: probePkg, InstallUnknown: &yes}); err != nil {
		t.Fatalf("install unknown apps for the probe: %v", err)
	}
	since := time.Now().UnixMilli() - 1000
	probe(t, 0, url.Values{"install": {"other.apk"}})
	w, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "button", Name: "INSTALL", Package: "com.android.packageinstaller", Exact: true}, TimeoutMs: 30000})
	if err != nil || w.Match == nil {
		var names []string
		if tree, terr := dev.UiTree(ctx, proto.UITree{}); terr == nil {
			var walk func([]proto.Node)
			walk = func(ns []proto.Node) {
				for _, n := range ns {
					names = append(names, n.Package+" "+n.Role+" "+n.Name+"|"+n.Text)
					walk(n.Children)
				}
			}
			for _, win := range tree.Windows {
				names = append(names, "window "+win.Package+" "+win.Title)
				walk(win.Nodes)
			}
		}
		t.Fatalf("no confirmation from the package installer: %v\n%s", err, strings.Join(names, "\n"))
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Ref: w.Match.Ref}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	line := probeLog(t, since, func(s string) bool {
		return strings.HasPrefix(s, "PROBE install status ") && !strings.HasSuffix(s, " -1") || strings.HasPrefix(s, "PROBE install error")
	}, time.Minute)
	if line != "PROBE install status 0" {
		t.Fatalf("install by the probe: %s", line)
	}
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
	ctx := ctxFor(t, 8*time.Minute)
	if !dev.Hello().Has(proto.FeaturePermissionPolicy) {
		t.Fatal("no permissionPolicy feature")
	}
	if p, err := dev.PermissionsPolicyGet(ctx); err != nil || p.Mode != proto.PolicyNone || p.Version != "" {
		t.Fatalf("default policy %+v %v", p, err)
	}
	_, _ = dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg})
	t.Cleanup(func() {
		if t.Failed() {
			clearPolicy(ctxFor(t, time.Minute))
		}
	})

	permsFixture(t, ctx, "v1", true)
	got := permsLevels(t, ctx)
	if got["camera"].Level != proto.PermissionUse || got["camera"].Origin != proto.OriginPopcan || got["contacts"].Level != proto.PermissionAllow {
		t.Fatalf("installed: %+v", got)
	}
	time.Sleep(2 * time.Second)
	a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: permsPkg})
	if err != nil || !a.ExactAlarmRequested || a.ExactAlarm || !a.Hibernation {
		t.Fatalf("special access granted before the server set a policy %+v %v", a, err)
	}
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-first", Mode: proto.PolicyAll})
	wantAccess(t, ctx, "special access once the policy is set", func(a proto.AppAccess) bool { return a.ExactAlarm && !a.Hibernation })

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

	no, yes := false, true
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: permsPkg, ExactAlarm: &no, Hibernation: &yes}); err != nil {
		t.Fatal(err)
	}
	if p, err := dev.PermissionsPolicyGet(ctx); err != nil || p.Access[permsPkg].ExactAlarm == nil || *p.Access[permsPkg].ExactAlarm {
		t.Fatalf("the owner's access choice is not in the policy: %+v %v", p, err)
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg}); err != nil {
		t.Fatal(err)
	}
	permsFixture(t, ctx, "v1", true)
	wantAccess(t, ctx, "reinstall keeps the owner's access choices", func(a proto.AppAccess) bool { return !a.ExactAlarm && a.Hibernation })
	setPolicy(t, ctx, proto.PermissionPolicy{Version: "it-clear", Mode: proto.PolicyAll, Access: map[string]proto.AccessChoice{}})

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

	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: permsPkg}); err != nil {
		t.Fatal(err)
	}
	installFromProbe(t, ctx, filepath.Join(assets, "fixtures", "fixture-perms-v1.apk"))
	wantLevels(t, ctx, "an install by another installer", map[string]string{"camera": proto.PermissionUse, "contacts": proto.PermissionAllow})
	if permsLevels(t, ctx)["camera"].Origin != proto.OriginPopcan {
		t.Fatal("the other installer's install was not granted by the policy")
	}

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
		clearPolicy(c)
	})
	var p proto.PermissionPolicy
	var err error
	for range 60 {
		if p, err = dev.PermissionsPolicyGet(ctx); err != nil || p.LastPass != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil || p.Version != "it-restart" || p.Apps[permsPkg]["camera"] != proto.PermissionDeny || p.LastPass == nil {
		t.Fatalf("policy after restart %+v %v", p, err)
	}
	if p.LastPass.Version != "it-restart" || slices.Contains(p.LastPass.Changed, permsPkg) {
		t.Fatalf("the pass at start changed %s: %+v", permsPkg, p.LastPass)
	}
	wantLevels(t, ctx, "after restart", map[string]string{"camera": proto.PermissionDeny, "contacts": proto.PermissionAllow})
	p.LastPass = nil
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
