//go:build it && linux

package it

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func probePerms(t *testing.T, names ...string) map[string]bool {
	t.Helper()
	for range 3 {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"perms": {strings.Join(names, ",")}})
		prefix := "PROBE perms " + id + " "
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			r, err := dev.LogsRead(ctxFor(t, 10*time.Second), proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: since, Max: 1000})
			if err == nil {
				for _, e := range r.Entries {
					if rest, ok := strings.CutPrefix(e.Message, prefix); ok {
						out := map[string]bool{}
						for _, kv := range strings.Fields(rest) {
							k, v, _ := strings.Cut(kv, "=")
							out[k] = v == "1"
						}
						return out
					}
				}
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	t.Fatal("the probe never reported its permissions")
	return nil
}

func level(p proto.AppPermissions, group string) string {
	for _, l := range p.Permissions {
		if l.Group == group {
			return l.Level
		}
	}
	return ""
}

func setLevel(t *testing.T, ctx context.Context, group, lv string) {
	t.Helper()
	p, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: probePkg, Group: group, Level: lv})
	if err != nil || level(p, group) != lv {
		t.Fatalf("apps.permissions.set %s %s: %s %v", group, lv, level(p, group), err)
	}
}

func TestAppsPermissions(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	p, err := dev.AppsPermissions(ctx, proto.PackageRef{Package: probePkg})
	if err != nil {
		t.Fatal(err)
	}
	if level(p, "camera") != proto.PermissionUse || level(p, "location") != proto.PermissionAllow || level(p, "mic") != proto.PermissionUse ||
		level(p, "contacts") != proto.PermissionAllow || level(p, "sms") != proto.PermissionAllow || !slices.Contains(p.NotRequested, "calendar") {
		t.Fatalf("granted probe: %+v", p)
	}
	t.Cleanup(func() {
		c := ctxFor(t, time.Minute)
		for g, lv := range map[string]string{"camera": "use", "location": "allow", "contacts": "allow"} {
			_, _ = dev.AppsPermissionsSet(c, proto.AppPermissionSet{Package: probePkg, Group: g, Level: lv})
		}
	})

	setLevel(t, ctx, "location", proto.PermissionUse)
	if got := probePerms(t, "ACCESS_FINE_LOCATION", "ACCESS_BACKGROUND_LOCATION"); !got["ACCESS_FINE_LOCATION"] || got["ACCESS_BACKGROUND_LOCATION"] {
		t.Fatalf("location use as the probe sees it: %v", got)
	}
	setLevel(t, ctx, "camera", proto.PermissionDeny)
	if got := probePerms(t, "CAMERA"); got["CAMERA"] {
		t.Fatal("camera deny: the probe still holds CAMERA")
	}
	setLevel(t, ctx, "camera", proto.PermissionAsk)
	setLevel(t, ctx, "contacts", proto.PermissionAsk)
	if got := probePerms(t, "CAMERA", "READ_CONTACTS"); got["CAMERA"] || got["READ_CONTACTS"] {
		t.Fatalf("ask: %v", got)
	}
	setLevel(t, ctx, "camera", proto.PermissionUse)
	setLevel(t, ctx, "location", proto.PermissionAllow)
	setLevel(t, ctx, "contacts", proto.PermissionAllow)
	if got := probePerms(t, "CAMERA", "ACCESS_BACKGROUND_LOCATION", "READ_CONTACTS"); !got["CAMERA"] || !got["ACCESS_BACKGROUND_LOCATION"] || !got["READ_CONTACTS"] {
		t.Fatalf("granted again: %v", got)
	}

	for _, c := range []struct {
		set  proto.AppPermissionSet
		code string
	}{
		{proto.AppPermissionSet{Package: probePkg, Group: "camera", Level: proto.PermissionAllow}, proto.CodeBadParams},
		{proto.AppPermissionSet{Package: probePkg, Group: "body", Level: proto.PermissionAllow}, proto.CodeBadParams},
		{proto.AppPermissionSet{Package: probePkg, Group: "calendar", Level: proto.PermissionAllow}, proto.CodeNotFound},
		{proto.AppPermissionSet{Package: proto.SystemApp, Group: "contacts", Level: proto.PermissionDeny}, proto.CodeRejected},
	} {
		if _, err := dev.AppsPermissionsSet(ctx, c.set); !proto.IsCode(err, c.code) {
			t.Errorf("%+v: %v, want %s", c.set, err, c.code)
		}
	}
}

func TestAppsEnabled(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	t.Cleanup(func() {
		_, _ = dev.AppsEnabledSet(ctxFor(t, time.Minute), proto.AppEnabled{Package: probePkg, Enabled: true})
	})
	if e, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: probePkg, Enabled: false}); err != nil || e.Enabled {
		t.Fatalf("disable: %+v %v", e, err)
	}
	apps, err := dev.AppsList(ctx, proto.AppsList{})
	if err != nil || slices.ContainsFunc(apps.Apps, func(a proto.App) bool { return a.Package == probePkg }) {
		t.Fatalf("apps.list after disable: %v", err)
	}
	l, err := dev.PackagesList(ctx, proto.PackagesList{})
	if err != nil || !slices.ContainsFunc(l.Packages, func(p proto.InstalledPackage) bool { return p.Package == probePkg && !p.Enabled }) {
		t.Fatalf("packages.list after disable: %v", err)
	}
	if e, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: probePkg, Enabled: true}); err != nil || !e.Enabled {
		t.Fatalf("enable: %+v %v", e, err)
	}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatalf("launch after enable: %v", err)
	}
	for _, pkg := range []string{proto.SystemApp, "android", "com.android.settings", "com.android.systemui", "org.chromium.chrome"} {
		if _, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: pkg, Enabled: false}); !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("disable %s: %v", pkg, err)
		}
	}
}

func sizeOf(t *testing.T, ctx context.Context, pkg string) proto.AppSize {
	t.Helper()
	s, err := dev.AppsSizes(ctx, proto.AppsSizes{Packages: []string{pkg, "app.popcan.missing"}})
	if err != nil || len(s.Sizes) != 1 || s.Sizes[0].Package != pkg {
		t.Fatalf("apps.sizes %+v: %v", s, err)
	}
	return s.Sizes[0]
}

func TestAppsSizesAndStorage(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	before := sizeOf(t, ctx, probePkg)
	if before.App <= 0 {
		t.Fatalf("probe code size %d", before.App)
	}
	const n = 4 << 20
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"write": {"4194304"}})
	probeLog(t, since, func(s string) bool { return s == "PROBE write "+id+" done" }, 30*time.Second)
	after := sizeOf(t, ctx, probePkg)
	if after.Data-before.Data < n*9/10 || after.Cache-before.Cache < n*9/10 {
		t.Fatalf("sizes before %+v after %+v", before, after)
	}
	all, err := dev.AppsSizes(ctx, proto.AppsSizes{})
	if err != nil || len(all.Sizes) < 10 || !slices.IsSortedFunc(all.Sizes, func(a, b proto.AppSize) int { return strings.Compare(a.Package, b.Package) }) {
		t.Fatalf("every package: %d %v", len(all.Sizes), err)
	}
	st, err := dev.DeviceStorage(ctx)
	if err != nil || st.DataTotal < 1<<30 || st.DataBytes <= 0 || st.DataFree <= 0 || st.DataBytes+st.DataFree != st.DataTotal {
		t.Fatalf("device.storage %+v %v", st, err)
	}
}

func TestAppsAccess(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	a, err := dev.AppsAccess(ctx, proto.PackageRef{Package: probePkg})
	if err != nil || a.Battery != proto.BatteryOptimized || !a.BackgroundData || !a.OpenLinks || !a.OverlayRequested || !a.InstallUnknownRequested {
		t.Fatalf("defaults %+v %v", a, err)
	}
	yes, no := true, false
	t.Cleanup(func() {
		_, _ = dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Battery: proto.BatteryOptimized,
			BackgroundData: &yes, Overlay: &no, InstallUnknown: &no, OpenLinks: &yes})
	})
	for _, c := range []struct {
		set   proto.AppAccessSet
		check func(proto.AppAccess) bool
	}{
		{proto.AppAccessSet{Package: probePkg, Battery: proto.BatteryUnrestricted}, func(a proto.AppAccess) bool { return a.Battery == proto.BatteryUnrestricted }},
		{proto.AppAccessSet{Package: probePkg, Battery: proto.BatteryRestricted}, func(a proto.AppAccess) bool { return a.Battery == proto.BatteryRestricted }},
		{proto.AppAccessSet{Package: probePkg, BackgroundData: &no}, func(a proto.AppAccess) bool {
			return !a.BackgroundData && a.Battery == proto.BatteryRestricted
		}},
		{proto.AppAccessSet{Package: probePkg, Overlay: &yes, InstallUnknown: &yes}, func(a proto.AppAccess) bool { return a.Overlay && a.InstallUnknown }},
		{proto.AppAccessSet{Package: probePkg, OpenLinks: &no}, func(a proto.AppAccess) bool { return !a.OpenLinks }},
		{proto.AppAccessSet{Package: probePkg, Battery: proto.BatteryOptimized, BackgroundData: &yes, Overlay: &no, InstallUnknown: &no, OpenLinks: &yes},
			func(a proto.AppAccess) bool {
				return a.Battery == proto.BatteryOptimized && a.BackgroundData && !a.Overlay && !a.InstallUnknown && a.OpenLinks
			}},
	} {
		got, err := dev.AppsAccessSet(ctx, c.set)
		if err != nil || !c.check(got) {
			t.Fatalf("access.set %+v: %+v %v", c.set, got, err)
		}
		if again, err := dev.AppsAccess(ctx, proto.PackageRef{Package: probePkg}); err != nil || !c.check(again) {
			t.Fatalf("access after %+v: %+v %v", c.set, again, err)
		}
	}
	if !dev.Hello().Has(proto.FeatureLinkSelection) {
		t.Fatal("no linkSelection feature")
	}
	{
		t.Cleanup(func() {
			_, _ = dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Links: &no, AllFiles: &no})
		})
		for _, c := range []struct {
			set   proto.AppAccessSet
			check func(proto.AppAccess) bool
		}{
			{proto.AppAccessSet{Package: probePkg, OpenLinks: &no}, func(a proto.AppAccess) bool {
				return !a.Links && slices.Equal(a.Domains, []string{"links.popcan.test"}) && len(a.SelectedDomains) == 0
			}},
			{proto.AppAccessSet{Package: probePkg, Links: &yes}, func(a proto.AppAccess) bool {
				return a.Links && a.OpenLinks && slices.Equal(a.SelectedDomains, []string{"links.popcan.test"}) && len(a.TakenDomains) == 0
			}},
			{proto.AppAccessSet{Package: probePkg, Links: &no}, func(a proto.AppAccess) bool { return !a.Links && a.OpenLinks && len(a.SelectedDomains) == 0 }},
			{proto.AppAccessSet{Package: probePkg, AllFiles: &yes}, func(a proto.AppAccess) bool { return a.AllFiles && a.AllFilesRequested }},
			{proto.AppAccessSet{Package: probePkg, AllFiles: &no}, func(a proto.AppAccess) bool { return !a.AllFiles }},
		} {
			got, err := dev.AppsAccessSet(ctx, c.set)
			if err != nil || !c.check(got) {
				t.Fatalf("access.set %+v: %+v %v", c.set, got, err)
			}
			if again, err := dev.AppsAccess(ctx, proto.PackageRef{Package: probePkg}); err != nil || !c.check(again) {
				t.Fatalf("access after %+v: %+v %v", c.set, again, err)
			}
		}
	}
	if c, err := dev.AppsAccess(ctx, proto.PackageRef{Package: "org.chromium.chrome"}); err != nil || c.OverlayRequested {
		t.Fatalf("chromium %+v %v", c, err)
	}
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: "org.chromium.chrome", Overlay: &yes}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("overlay for an app that doesn't request it: %v", err)
	}
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: proto.SystemApp, Battery: proto.BatteryRestricted}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("system app: %v", err)
	}
}

func TestPackageExport(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: fixturePkg}) })
	r, err := install(ctx, filepath.Join(assets, "fixtures", "fixture.apks"), "it-export-apks", false)
	if err != nil {
		t.Fatal(err)
	}
	signers := func() []string {
		l, err := dev.PackagesList(ctx, proto.PackagesList{})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range l.Packages {
			if p.Package == fixturePkg {
				return p.Signers
			}
		}
		t.Fatal("fixture not listed")
		return nil
	}
	first := signers()
	if len(first) != 1 || len(first[0]) != 64 {
		t.Fatalf("signers %v", first)
	}
	d, err := dev.PackagesExport(ctx, proto.PackageRef{Package: fixturePkg})
	if err != nil || len(d.Files) != len(r.Splits) || d.Files[0].Name != "base.apk" || !slices.Equal(d.Signers, first) {
		t.Fatalf("packages.export %+v (installed splits %v): %v", d, r.Splits, err)
	}
	e, err := dev.ExportPackage(ctx, proto.PackageRef{Package: fixturePkg})
	if err != nil {
		t.Fatal(err)
	}
	type file struct {
		name string
		data []byte
	}
	var files []file
	for {
		f, rd, err := e.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("export: %v", err)
		}
		b, err := io.ReadAll(rd)
		if err != nil || int64(len(b)) != f.Size {
			t.Fatalf("%s: %d bytes of %d: %v", f.Name, len(b), f.Size, err)
		}
		files = append(files, file{f.Name, b})
	}
	e.Close()
	if len(files) != len(d.Files) {
		t.Fatalf("exported %d files, described %d", len(files), len(d.Files))
	}
	if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg}); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i, f := range files {
		id := "it-export-" + strings.TrimSuffix(f.name, ".apk")
		res, err := dev.Upload(ctx, proto.UploadHeader{ID: id, Name: f.name, Size: int64(len(f.data))}, bytes.NewReader(f.data))
		sum := sha256.Sum256(f.data)
		if err != nil || res.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("upload %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	again, err := installUploads(ctx, proto.InstallRequest{Uploads: ids, Splits: "all"})
	if err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	slices.Sort(r.Splits)
	slices.Sort(again.Splits)
	if again.Package != fixturePkg || !slices.Equal(again.Splits, r.Splits) || !slices.Equal(signers(), first) {
		t.Fatalf("reinstalled %+v, first %v", again, r.Splits)
	}
	if _, err := dev.ExportPackage(ctx, proto.PackageRef{Package: "app.popcan.missing"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("missing package: %v", err)
	}
}

func imeEditor(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	box := proto.Selector{Role: "textbox", Name: "Message", Package: probePkg}
	w, err := dev.UiWait(ctx, proto.UIWait{Selector: box, TimeoutMs: 15000})
	if err != nil || w.Match == nil {
		t.Fatalf("ui.wait: %v", err)
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Ref: w.Match.Ref, Action: "setText", Value: "seed"}); err != nil {
		t.Fatalf("setText: %v", err)
	}
	b := w.Match.Bounds
	if _, err := dev.InputTap(ctx, proto.Tap{X: float64(b[0]+b[2]) / 2, Y: float64(b[1]+b[3]) / 2}); err != nil {
		t.Fatalf("tap: %v", err)
	}
}

func imeState(t *testing.T, ctx context.Context, ok func(proto.ImeState) bool) proto.ImeState {
	t.Helper()
	for {
		s, err := dev.ImeState(ctx)
		if err == nil && ok(s) {
			return s
		}
		select {
		case <-ctx.Done():
			t.Fatalf("ime.state %+v %v", s, err)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func typeSuppressed(t *testing.T, ctx context.Context, text string) {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	imeEditor(t, ctx)
	imeState(t, ctx, func(s proto.ImeState) bool {
		return s.Active && s.Suppressed && s.Editor != nil && s.Editor.Package == probePkg
	})
	if err := dev.ImeCommit(ctx, proto.ImeText{Text: text}); err != nil {
		t.Fatalf("ime.commit: %v", err)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE text ") && strings.Contains(s, text) }, 20*time.Second)
	if _, err := dev.InputKey(ctx, proto.Key{Code: 29}); err != nil {
		t.Fatalf("input.key: %v", err)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE text ") && strings.Contains(s, text+"a") }, 20*time.Second)
	time.Sleep(time.Second)
	if s, err := dev.ImeState(ctx); err != nil || s.Shown {
		t.Fatalf("keyboard shown while suppressed: %+v %v", s, err)
	}
}

func TestImeSuppress(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	if s, err := dev.ImeSuppress(ctx, proto.ImeSuppress{On: true}); err != nil || !s.Suppressed {
		t.Fatalf("ime.suppress: %+v %v", s, err)
	}
	typeSuppressed(t, ctx, "quiet")
}

func TestImeSuppressAfterTheAppIsGone(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	before, err := dev.ImeState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = dev.ImeSuppress(ctxFor(t, time.Minute), proto.ImeSuppress{On: before.Suppressed}) })
	if _, err := dev.ImeSuppress(ctx, proto.ImeSuppress{On: false}); err != nil {
		t.Fatal(err)
	}
	imeEditor(t, ctx)
	imeState(t, ctx, func(s proto.ImeState) bool { return s.Active && s.Editor != nil && s.Editor.Package == probePkg })
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if s, err := dev.ImeSuppress(ctx, proto.ImeSuppress{On: true}); err != nil || !s.Suppressed {
		t.Fatalf("ime.suppress: %+v %v", s, err)
	}
}

func TestRestartImeSuppress(t *testing.T) {
	phase(t, "restart")
	ctx := ctxFor(t, 2*time.Minute)
	typeSuppressed(t, ctx, "still")
	if s, err := dev.ImeSuppress(ctx, proto.ImeSuppress{On: false}); err != nil || s.Suppressed {
		t.Fatalf("ime.suppress off: %+v %v", s, err)
	}
	imeEditor(t, ctx)
	imeState(t, ctx, func(s proto.ImeState) bool { return s.Shown && !s.Suppressed })
}

func TestVirtualDisplayAndFreeze(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	if err := dev.Hello().Require(proto.FeatureProfiles, proto.FeatureAppFreeze); err != nil {
		t.Fatal(err)
	}
	st, err := dev.DeviceState(ctx)
	if err != nil || !st.WiFi {
		t.Fatalf("device.state wifi=%v: %v", st.WiFi, err)
	}
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, Display: d.ID}); err != nil {
		t.Fatal(err)
	}
	box := proto.Selector{Role: "textbox", Name: "Message", Package: probePkg, Display: &d.ID}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: box, TimeoutMs: 20000}); err != nil {
		t.Fatalf("ui.wait: %v", err)
	}
	var shot proto.ScreenshotResult
	for range 10 {
		shot, err = dev.DisplayScreenshot(ctx, proto.Screenshot{ID: d.ID, Format: "jpeg"})
		if err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil || shot.Width != 720 || shot.Height != 1600 || !isJPEG(shot.JPEG) {
		t.Fatalf("virtual screenshot %dx%d: %v", shot.Width, shot.Height, err)
	}
	if err := streamStarts(t, d.ID); err != nil {
		t.Fatalf("virtual stream: %v", err)
	}
	fz, err := dev.AppsFreeze(ctx, proto.AppFreeze{Package: probePkg, Frozen: proto.Bool(true)})
	if err != nil || !fz.Frozen || len(fz.PIDs) == 0 {
		t.Fatalf("freeze true: %+v: %v", fz, err)
	}
	uf, err := dev.AppsFreeze(ctx, proto.AppFreeze{Package: probePkg, Frozen: proto.Bool(false)})
	if err != nil || uf.Frozen {
		t.Fatalf("freeze false: %+v: %v", uf, err)
	}
}

func TestCloneProfilesConcurrent(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	prof, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: "it-clone"})
	if err != nil {
		t.Fatal(err)
	}
	if prof.User <= 0 || prof.Type != "clone" || !prof.Running {
		t.Fatalf("profiles.ensure: %+v", prof)
	}
	t.Cleanup(func() {
		_, _ = dev.ProfilesRemove(ctxFor(t, 30*time.Second), proto.ProfileRef{User: prof.User})
	})
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: prof.User}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	d1, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d1.ID}) })
	d2, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1600, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d2.ID}) })

	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, Display: d1.ID, User: 0}); err != nil {
		t.Fatalf("launch user 0: %v", err)
	}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, Display: d2.ID, User: prof.User}); err != nil {
		t.Fatalf("launch clone %d: %v", prof.User, err)
	}
	for _, did := range []int{d1.ID, d2.ID} {
		box := proto.Selector{Role: "textbox", Name: "Message", Package: probePkg, Display: &did}
		if _, err := dev.UiWait(ctx, proto.UIWait{Selector: box, TimeoutMs: 25000}); err != nil {
			t.Fatalf("ui.wait display %d: %v", did, err)
		}
	}
	running, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg})
	if err != nil {
		t.Fatalf("apps.running: %v", err)
	}
	wantCloneUID := prof.User*100000 + probeUID
	var gotOwner, gotClone bool
	for _, p := range running.Processes {
		if p.UID == probeUID {
			gotOwner = true
		}
		if p.UID == wantCloneUID {
			gotClone = true
		}
	}
	if !gotOwner || !gotClone {
		t.Fatalf("missing uids owner(%d)=%v clone(%d)=%v processes=%+v", probeUID, gotOwner, wantCloneUID, gotClone, running.Processes)
	}
	tasks, err := dev.TasksList(ctx, proto.TasksList{})
	if err != nil {
		t.Fatalf("tasks.list: %v", err)
	}
	var task0, taskClone bool
	for _, tk := range tasks.Tasks {
		if tk.Display == d1.ID && tk.Package == probePkg && tk.User == 0 {
			task0 = true
		}
		if tk.Display == d2.ID && tk.Package == probePkg && tk.User == prof.User {
			taskClone = true
		}
	}
	if !task0 || !taskClone {
		t.Fatalf("tasks missing user separation task0=%v taskClone=%v tasks=%+v", task0, taskClone, tasks.Tasks)
	}
	if _, err := dev.ClipboardSet(ctx, proto.ClipSet{User: 0, Text: "owner-clip"}); err != nil {
		t.Fatalf("clipboard.set user 0: %v", err)
	}
	if _, err := dev.ClipboardSet(ctx, proto.ClipSet{User: prof.User, Text: "clone-clip"}); err != nil {
		t.Fatalf("clipboard.set clone: %v", err)
	}
	c0, err := dev.ClipboardGet(ctx)
	if err != nil || c0.Text != "owner-clip" {
		t.Fatalf("clipboard.get user 0: %+v %v", c0, err)
	}
	cu, err := dev.ClipboardGetFor(ctx, proto.UserRef{User: prof.User})
	if err != nil || cu.Text != "clone-clip" {
		t.Fatalf("clipboard.get clone %d: %+v %v", prof.User, cu, err)
	}
}
