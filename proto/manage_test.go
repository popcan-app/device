package proto_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"slices"
	"testing"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

func appState() prototest.State {
	st := prototest.Default()
	st.Packages[0].Signers = []string{"aa"}
	st.Permissions = []proto.AppPermissions{{Package: "app.example", NotRequested: []string{"phone"}, Permissions: []proto.PermissionLevel{
		{Group: "camera", Level: proto.PermissionAsk, Levels: []string{"use", "ask", "deny"}},
		{Group: "contacts", Level: proto.PermissionDeny, Levels: []string{"allow", "ask", "deny"}, Fixed: true},
	}}}
	st.Access = []proto.AppAccess{{Package: "app.example", Battery: proto.BatteryOptimized, BackgroundData: true, OpenLinks: true,
		VerifiedDomains: []string{"example.com"}, Domains: []string{"example.com", "example.net", "example.org", "example.xyz"}, TakenDomains: []string{"example.xyz"}, OverlayRequested: true}}
	st.Sizes = []proto.AppSize{{Package: "app.example", App: 100, Data: 20, Cache: 3}, {Package: "app.gone", App: 1}}
	st.APKs = map[string][]prototest.APK{"app.example": {{Name: "base.apk", Data: []byte("base bytes")}, {Name: "split_config.xxhdpi.apk", Split: "config.xxhdpi", Data: []byte("dpi")}}}
	st.Core = []string{"android"}
	st.Storage = proto.DeviceStorage{DataBytes: 3, DataTotal: 10, DataFree: 7}
	return st
}

func TestAppSettings(t *testing.T) {
	_, c := dial(t, appState())
	x := ctx(t)
	for _, f := range []string{proto.FeatureAppPermissions, proto.FeatureAppEnabled, proto.FeatureAppSizes, proto.FeatureAppAccess,
		proto.FeaturePackageExport, proto.FeaturePackageSigners, proto.FeatureImeSuppress, proto.FeatureDeviceStorage} {
		if !c.Hello().Has(f) {
			t.Fatalf("no feature %s", f)
		}
	}
	p, err := c.AppsPermissionsSet(x, proto.AppPermissionSet{Package: "app.example", Group: "camera", Level: proto.PermissionUse})
	if err != nil || p.Permissions[0].Level != proto.PermissionUse || !slices.Equal(p.NotRequested, []string{"phone"}) {
		t.Fatalf("permissions.set %+v %v", p, err)
	}
	for _, c2 := range []struct {
		set  proto.AppPermissionSet
		code string
	}{
		{proto.AppPermissionSet{Package: "app.example", Group: "camera", Level: proto.PermissionAllow}, proto.CodeBadParams},
		{proto.AppPermissionSet{Package: "app.example", Group: "contacts", Level: proto.PermissionAllow}, proto.CodeRejected},
		{proto.AppPermissionSet{Package: "app.example", Group: "sms", Level: proto.PermissionAllow}, proto.CodeNotFound},
		{proto.AppPermissionSet{Package: "app.example", Group: "body", Level: proto.PermissionAllow}, proto.CodeBadParams},
		{proto.AppPermissionSet{Package: "app.missing", Group: "camera", Level: proto.PermissionUse}, proto.CodeNotFound},
	} {
		if _, err := c.AppsPermissionsSet(x, c2.set); !proto.IsCode(err, c2.code) {
			t.Fatalf("%+v: %v, want %s", c2.set, err, c2.code)
		}
	}
	if p, err := c.AppsPermissions(x, proto.PackageRef{Package: "app.example"}); err != nil || p.Permissions[0].Level != proto.PermissionUse {
		t.Fatalf("permissions %+v %v", p, err)
	}

	if e, err := c.AppsEnabledSet(x, proto.AppEnabled{Package: "app.example"}); err != nil || e.Enabled {
		t.Fatalf("enabled.set %+v %v", e, err)
	}
	if l, err := c.PackagesList(x, proto.PackagesList{}); err != nil || l.Packages[0].Enabled || !slices.Equal(l.Packages[0].Signers, []string{"aa"}) {
		t.Fatalf("packages.list %+v %v", l, err)
	}

	if s, err := c.AppsSizes(x, proto.AppsSizes{}); err != nil || len(s.Sizes) != 1 || s.Sizes[0].Data != 20 {
		t.Fatalf("sizes %+v %v", s, err)
	}

	yes := true
	a, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", Battery: proto.BatteryRestricted, Overlay: &yes})
	if err != nil || a.Battery != proto.BatteryRestricted || !a.Overlay || !slices.Equal(a.VerifiedDomains, []string{"example.com"}) {
		t.Fatalf("access.set %+v %v", a, err)
	}
	if _, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", InstallUnknown: &yes}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("installUnknown not requested: %v", err)
	}
	if _, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", Battery: "always"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("bad battery: %v", err)
	}

	no := false
	if !c.Hello().Has(proto.FeatureLinkSelection) {
		t.Fatal("no linkSelection feature")
	}
	if a.Links || len(a.SelectedDomains) != 0 {
		t.Fatalf("links before selection %+v", a)
	}
	a, err = c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", OpenLinks: &no})
	if err != nil || a.OpenLinks {
		t.Fatalf("openLinks off %+v %v", a, err)
	}
	a, err = c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", Links: &yes})
	if err != nil || !a.Links || !a.OpenLinks || !slices.Equal(a.SelectedDomains, []string{"example.net", "example.org"}) ||
		!slices.Equal(a.TakenDomains, []string{"example.xyz"}) {
		t.Fatalf("links on %+v %v", a, err)
	}
	if a, err = c.AppsAccess(x, proto.PackageRef{Package: "app.example"}); err != nil || !a.Links {
		t.Fatalf("links after selection %+v %v", a, err)
	}
	if a, err = c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", Links: &no}); err != nil || a.Links || len(a.SelectedDomains) != 0 || !a.OpenLinks {
		t.Fatalf("links off %+v %v", a, err)
	}
	if _, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.gone", Links: &yes}); err == nil {
		t.Fatal("links for a missing app")
	}

	if s, err := c.ImeSuppress(x, proto.ImeSuppress{On: true}); err != nil || !s.Suppressed {
		t.Fatalf("ime.suppress %+v %v", s, err)
	}
	if s, err := c.ImeState(x); err != nil || !s.Suppressed {
		t.Fatalf("ime.state %+v %v", s, err)
	}
	if s, err := c.DeviceStorage(x); err != nil || s.DataBytes+s.DataFree != s.DataTotal {
		t.Fatalf("device.storage %+v %v", s, err)
	}
}

func TestPermissionPolicy(t *testing.T) {
	st := appState()
	st.Permissions[0].Permissions[0].Origin = proto.OriginPopcan
	st.Access[0].ExactAlarmRequested = true
	_, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeaturePermissionPolicy) {
		t.Fatal("no permissionPolicy feature")
	}
	p, err := c.PermissionsPolicyGet(x)
	if err != nil || p.Mode != proto.PolicyNone || p.Version != "" || !slices.Equal(p.Special, proto.PermissionSpecials) {
		t.Fatalf("default policy %+v %v", p, err)
	}
	for _, c2 := range []struct {
		name string
		set  proto.PermissionPolicy
		ok   bool
	}{
		{"all", proto.PermissionPolicy{Version: "v1", Mode: proto.PolicyAll, Exclude: []string{"sms"}}, true},
		{"off", proto.PermissionPolicy{Version: "v2", Mode: proto.PolicyOff, Special: []string{proto.SpecialBattery}}, true},
		{"unknown mode", proto.PermissionPolicy{Mode: "some"}, false},
		{"unknown special", proto.PermissionPolicy{Mode: proto.PolicyAll, Special: []string{"vpn"}}, false},
		{"unknown group", proto.PermissionPolicy{Mode: proto.PolicyAll, Exclude: []string{"body"}}, false},
		{"bad level", proto.PermissionPolicy{Mode: proto.PolicyAll, Apps: map[string]map[string]string{"app.example": {"camera": "always"}}}, false},
	} {
		got, err := c.PermissionsPolicySet(x, c2.set)
		if c2.ok && (err != nil || got.Version != c2.set.Version || got.Mode != c2.set.Mode) {
			t.Errorf("%s: %+v %v", c2.name, got, err)
		}
		if !c2.ok && !proto.IsCode(err, proto.CodeBadParams) {
			t.Errorf("%s: %v, want bad_params", c2.name, err)
		}
	}
	perm, err := c.AppsPermissionsSet(x, proto.AppPermissionSet{Package: "app.example", Group: "camera", Level: proto.PermissionDeny})
	if err != nil || perm.Permissions[0].Origin != proto.OriginOwner {
		t.Fatalf("owner's choice %+v %v", perm, err)
	}
	if p, err := c.PermissionsPolicyGet(x); err != nil || p.Apps["app.example"]["camera"] != proto.PermissionDeny {
		t.Fatalf("choice not in the policy %+v %v", p, err)
	}
	if p, err := c.PermissionsPolicySet(x, proto.PermissionPolicy{Version: "v3", Mode: proto.PolicyAll}); err != nil || p.Apps["app.example"]["camera"] != proto.PermissionDeny {
		t.Fatalf("a policy without apps keeps the choices %+v %v", p, err)
	}
	perm, err = c.AppsPermissionsSet(x, proto.AppPermissionSet{Package: "app.example", Group: "camera", Level: proto.PermissionDefault})
	if err != nil || perm.Permissions[0].Origin != proto.OriginPopcan {
		t.Fatalf("default %+v %v", perm, err)
	}
	if p, err := c.PermissionsPolicyGet(x); err != nil || len(p.Apps) != 0 {
		t.Fatalf("choice kept after default %+v %v", p, err)
	}
	yes := true
	if a, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", ExactAlarm: &yes, Hibernation: &yes}); err != nil || !a.ExactAlarm || !a.Hibernation {
		t.Fatalf("access exact alarm %+v %v", a, err)
	}
	if p, err := c.PermissionsPolicyGet(x); err != nil || p.Access["app.example"].ExactAlarm == nil || !*p.Access["app.example"].ExactAlarm || p.Access["app.example"].FullScreen != nil {
		t.Fatalf("access choice not in the policy %+v %v", p, err)
	}
	if _, err := c.AppsPermissionsSet(x, proto.AppPermissionSet{Package: "app.example", Group: "camera", Level: proto.PermissionDeny}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		set          proto.PermissionPolicy
		apps, access int
	}{
		{"nil keeps", proto.PermissionPolicy{Version: "v4", Mode: proto.PolicyAll}, 1, 1},
		{"empty clears", proto.PermissionPolicy{Version: "v5", Mode: proto.PolicyAll, Apps: map[string]map[string]string{}, Access: map[string]proto.AccessChoice{}}, 0, 0},
	} {
		if p, err := c.PermissionsPolicySet(x, tc.set); err != nil || len(p.Apps) != tc.apps || len(p.Access) != tc.access {
			t.Fatalf("%s: %+v %v", tc.name, p, err)
		}
	}
	bad := "always"
	if _, err := c.PermissionsPolicySet(x, proto.PermissionPolicy{Mode: proto.PolicyAll, Access: map[string]proto.AccessChoice{"app.example": {Battery: bad}}}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("bad battery choice: %v", err)
	}
	if _, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", FullScreen: &yes}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("full screen not requested: %v", err)
	}
}

func TestAppSettingsPerUser(t *testing.T) {
	st := appState()
	st.Profiles = []proto.Profile{{User: 0, Type: "owner"}, {User: 10, Type: "clone", Name: "Work"}, {User: 11, Type: "clone", Name: "Other"}}
	st.Packages[0].Users = []int{0, 10}
	st.Packages = append(st.Packages, proto.InstalledPackage{Package: "app.copy", Users: []int{10}, Enabled: true, Signers: []string{"bb"}})
	st.Apps = append(st.Apps, proto.App{Package: "app.copy", Label: "Copy"})
	work := st.Permissions[0]
	work.User, work.Permissions = 10, slices.Clone(work.Permissions)
	st.Permissions = append(st.Permissions, work)
	st.Sizes = append(st.Sizes, proto.AppSize{Package: "app.copy", App: 5})
	st.APKs["app.copy"] = []prototest.APK{{Name: "base.apk", Data: []byte("copy")}}
	_, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeatureAppUsers) || !c.Hello().Has(proto.FeatureAppFrozen) {
		t.Fatal("no features")
	}
	p, err := c.AppsPermissionsSet(x, proto.AppPermissionSet{Package: "app.example", User: 10, Group: "camera", Level: proto.PermissionDeny})
	if err != nil || p.User != 10 || p.Permissions[0].Level != proto.PermissionDeny {
		t.Fatalf("set in the profile %+v %v", p, err)
	}
	if p, err := c.AppsPermissions(x, proto.PackageRef{Package: "app.example"}); err != nil || p.User != 0 || p.Permissions[0].Level != proto.PermissionAsk || p.Permissions[0].Origin == proto.OriginOwner {
		t.Fatalf("the main user got the profile's choice %+v %v", p, err)
	}
	pol, err := c.PermissionsPolicyGet(x)
	if err != nil || len(pol.Apps) != 0 || pol.Users[10].Apps["app.example"]["camera"] != proto.PermissionDeny || len(pol.Users) != 1 {
		t.Fatalf("policy %+v %v", pol, err)
	}
	if pol, err = c.PermissionsPolicySet(x, proto.PermissionPolicy{Version: "v1", Mode: proto.PolicyAll, Apps: map[string]map[string]string{}}); err != nil || len(pol.Users) != 1 {
		t.Fatalf("a policy without users dropped them %+v %v", pol, err)
	}
	choice := map[string]map[string]string{"app.copy": {"mic": proto.PermissionAsk}}
	if pol, err = c.PermissionsPolicySet(x, proto.PermissionPolicy{Version: "v2", Mode: proto.PolicyAll, Users: map[int]proto.UserChoices{11: {Apps: choice}, 77: {Apps: choice}}}); err != nil ||
		len(pol.Users) != 1 || pol.Users[11].Apps["app.copy"]["mic"] != proto.PermissionAsk {
		t.Fatalf("users replaced, an unknown one left out %+v %v", pol, err)
	}
	if _, err := c.PermissionsPolicySet(x, proto.PermissionPolicy{Mode: proto.PolicyAll, Users: map[int]proto.UserChoices{10: {Apps: map[string]map[string]string{"app.copy": {"mic": "always"}}}}}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("a bad level in a profile: %v", err)
	}
	if _, err := c.ProfilesRemove(x, proto.ProfileRef{User: 11}); err != nil {
		t.Fatal(err)
	}
	if pol, err = c.PermissionsPolicyGet(x); err != nil || pol.Users == nil || len(pol.Users) != 0 {
		t.Fatalf("choices of a removed profile %+v %v", pol, err)
	}

	yes := true
	if a, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", User: 10, Battery: proto.BatteryRestricted, Hibernation: &yes}); err != nil || a.User != 10 || a.Battery != proto.BatteryRestricted {
		t.Fatalf("access in the profile %+v %v", a, err)
	}
	if a, err := c.AppsAccess(x, proto.PackageRef{Package: "app.example"}); err != nil || a.Battery != proto.BatteryOptimized || a.Hibernation {
		t.Fatalf("access of the main user %+v %v", a, err)
	}
	if _, err := c.AppsAccessSet(x, proto.AppAccessSet{Package: "app.example", User: 10, Battery: proto.BatteryUnrestricted}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("unrestricted for one user: %v", err)
	}

	copied := proto.PackageRef{Package: "app.copy", User: 10}
	for name, f := range map[string]func(proto.PackageRef) error{
		"permissions": func(p proto.PackageRef) error { _, err := c.AppsPermissions(x, p); return err },
		"access":      func(p proto.PackageRef) error { _, err := c.AppsAccess(x, p); return err },
		"describe":    func(p proto.PackageRef) error { _, err := c.PackagesExport(x, p); return err },
		"export": func(p proto.PackageRef) error {
			e, err := c.ExportPackage(x, p)
			if err == nil {
				_ = e.Close()
			}
			return err
		},
		"enabled": func(p proto.PackageRef) error {
			_, err := c.AppsEnabledSet(x, proto.AppEnabled{Package: p.Package, User: p.User})
			return err
		},
	} {
		if err := f(copied); err != nil {
			t.Errorf("%s in the profile: %v", name, err)
		}
		for _, p := range []proto.PackageRef{{Package: "app.copy"}, {Package: "app.copy", User: 12}} {
			if err := f(p); !proto.IsCode(err, proto.CodeNotFound) {
				t.Errorf("%s for user %d: %v", name, p.User, err)
			}
		}
	}
	if s, err := c.AppsSizes(x, proto.AppsSizes{User: 10}); err != nil || s.User != 10 || len(s.Sizes) != 2 {
		t.Fatalf("sizes %+v %v", s, err)
	}
	if a, err := c.AppsList(x, proto.AppsList{User: 10}); err != nil || len(a.Apps) != 2 || a.Apps[1].Label != "Copy" {
		t.Fatalf("apps.list %+v %v", a, err)
	}
	l, err := c.PackagesList(x, proto.PackagesList{AllUsers: true})
	if err != nil || !slices.Equal(l.Packages[1].DisabledUsers, []int{10}) || l.Packages[0].DisabledUsers != nil {
		t.Fatalf("disabledUsers %+v %v", l, err)
	}
	if r, err := c.DisplayLaunch(x, proto.DisplayLaunch{Package: "app.copy", User: 10, URI: "example://x"}); err != nil || r.User != 10 {
		t.Fatalf("display.launch %+v %v", r, err)
	}
}

func TestExportPackage(t *testing.T) {
	st := appState()
	_, c := dial(t, st)
	x := ctx(t)
	d, err := c.PackagesExport(x, proto.PackageRef{Package: "app.example"})
	if err != nil || len(d.Files) != 2 || d.Bytes != 13 || d.Files[1].Split != "config.xxhdpi" {
		t.Fatalf("packages.export %+v %v", d, err)
	}
	e, err := c.ExportPackage(x, proto.PackageRef{Package: "app.example"})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for i, want := range st.APKs["app.example"] {
		f, r, err := e.Next()
		if err != nil || f.Name != want.Name {
			t.Fatalf("file %d %+v %v", i, f, err)
		}
		if i == 0 {
			got, err := io.ReadAll(r)
			if err != nil || !bytes.Equal(got, want.Data) {
				t.Fatalf("file %d %q %v", i, got, err)
			}
		}
	}
	if _, _, err := e.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("after the last file: %v", err)
	}
	if _, err := c.ExportPackage(x, proto.PackageRef{Package: "app.missing"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func scripted(head string, body []byte, tail string) proto.Dialer {
	return proto.DialerFunc(func(context.Context, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			if _, err := bufio.NewReader(b).ReadBytes('\n'); err != nil {
				return
			}
			_, _ = b.Write([]byte(head + "\n"))
			_, _ = b.Write(body)
			_, _ = b.Write([]byte(tail + "\n"))
		}()
		return a, nil
	})
}

func TestExportHostileDevice(t *testing.T) {
	sum := sha256.Sum256([]byte("abc"))
	good := `{"ok":true,"sha256":["` + hex.EncodeToString(sum[:]) + `"]}`
	for _, c := range []struct {
		name, head, tail string
		body             []byte
		open             error
	}{
		{"path name", `{"ok":true,"package":"a","files":[{"name":"../x.apk","size":3}],"bytes":3}`, good, []byte("abc"), proto.ErrProtocol},
		{"wrong total", `{"ok":true,"package":"a","files":[{"name":"base.apk","size":3}],"bytes":4}`, good, []byte("abc"), proto.ErrProtocol},
		{"negative", `{"ok":true,"package":"a","files":[{"name":"base.apk","size":-3}],"bytes":-3}`, good, nil, proto.ErrProtocol},
		{"no files", `{"ok":true,"package":"a","files":[],"bytes":0}`, good, nil, proto.ErrProtocol},
		{"bad sum", `{"ok":true,"package":"a","files":[{"name":"base.apk","size":3}],"bytes":3}`, `{"ok":true,"sha256":["00"]}`, []byte("abc"), nil},
		{"short", `{"ok":true,"package":"a","files":[{"name":"base.apk","size":9}],"bytes":9}`, "", []byte("abc"), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, err := proto.ExportPackage(ctx(t), scripted(c.head, c.body, c.tail), proto.PackageRef{Package: "a"})
			if c.open != nil {
				if !errors.Is(err, c.open) {
					t.Fatalf("open: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer e.Close()
			var last error
			for range 3 {
				if _, r, err := e.Next(); err != nil {
					last = err
					break
				} else {
					_, _ = io.Copy(io.Discard, r)
				}
			}
			if last == nil || errors.Is(last, io.EOF) {
				t.Fatalf("accepted: %v", last)
			}
		})
	}
	sum2 := sha256.Sum256([]byte("abc"))
	e, err := proto.ExportPackage(ctx(t), scripted(`{"ok":true,"package":"a","files":[{"name":"base.apk","size":3}],"bytes":3}`, []byte("abc"),
		`{"ok":true,"sha256":["`+hex.EncodeToString(sum2[:])+`"]}`), proto.PackageRef{Package: "a"})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if _, _, err := e.Next(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("unread file not drained: %v", err)
	}
}

func TestDexopt(t *testing.T) {
	srv := prototest.New(prototest.Default())
	defer srv.Close()
	c, err := proto.Dial(ctx(t), srv.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Hello().Require(proto.FeatureDexopt); err != nil {
		t.Fatal(err)
	}
	if st, err := c.PackagesDexoptState(ctx(t)); err != nil || st != (proto.DexoptState{}) {
		t.Fatalf("before any job: %+v %v", st, err)
	}
	first, err := c.PackagesDexopt(ctx(t))
	if err != nil || !first.Started || !first.Running || first.StartedAt == 0 {
		t.Fatalf("start: %+v %v", first, err)
	}
	if again, err := c.PackagesDexopt(ctx(t)); err != nil || again != first {
		t.Fatalf("a second start joins the job: %+v %v", again, err)
	}
	if st, err := c.PackagesDexoptCancel(ctx(t)); err != nil || st.Running || st.Result != proto.DexoptCancelled || st.EndedAt == 0 {
		t.Fatalf("cancel: %+v %v", st, err)
	}
}

func FuzzExportPackage(f *testing.F) {
	sum := sha256.Sum256([]byte("abc"))
	f.Add([]byte(`{"ok":true,"package":"a","files":[{"name":"base.apk","size":3}],"bytes":3}` + "\nabc" + `{"ok":true,"sha256":["` + hex.EncodeToString(sum[:]) + `"]}` + "\n"))
	f.Add([]byte(`{"ok":false,"error":{"code":"not_found","message":"x"}}` + "\n"))
	f.Add([]byte(`{"ok":true,"files":[{"name":"a","size":1},{"name":"b","size":2}],"bytes":3}` + "\nxyz\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		d := proto.DialerFunc(func(context.Context, string) (net.Conn, error) {
			a, s := net.Pipe()
			go func() {
				defer s.Close()
				if _, err := bufio.NewReader(s).ReadBytes('\n'); err == nil {
					_, _ = s.Write(b)
				}
			}()
			return a, nil
		})
		e, err := proto.ExportPackage(context.Background(), d, proto.PackageRef{Package: "a"})
		if err != nil {
			return
		}
		defer e.Close()
		for range 600 {
			_, r, err := e.Next()
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, r)
		}
		t.Fatal("more files than the header allows")
	})
}

func TestServicesAndGoogleAccounts(t *testing.T) {
	st := prototest.Default()
	st.GoogleAccounts = []proto.GoogleAccount{{Email: "someone@example.com"}}
	_, c := dial(t, st)
	x := ctx(t)
	yes, no := true, false
	if s, err := c.ServicesState(x); err != nil || s.MicroG || s.Store || s.Push != "off" {
		t.Fatalf("services.state of a fresh device %+v %v", s, err)
	}
	if _, err := c.ServicesConfigure(x, proto.ServicesConfigure{}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("empty services.configure: %v", err)
	}
	for _, f := range []func() error{
		func() error { _, err := c.AccountsGoogleList(x); return err },
		func() error { _, err := c.AccountsGoogleAdd(x, proto.GoogleAccountAdd{}); return err },
		func() error {
			_, err := c.AccountsGoogleRemove(x, proto.GoogleAccount{Email: "someone@example.com"})
			return err
		},
	} {
		if err := f(); !proto.IsCode(err, proto.CodeRejected) {
			t.Fatalf("accounts.google.* while microG is off: %v", err)
		}
	}
	sub := c.Subscribe(8, proto.EventServicesChanged)
	defer sub.Close()
	for range 2 {
		if s, err := c.ServicesConfigure(x, proto.ServicesConfigure{MicroG: &yes}); err != nil || !s.MicroG || s.Store || s.Push != "real" {
			t.Fatalf("microg on %+v %v", s, err)
		}
	}
	if s, err := c.ServicesConfigure(x, proto.ServicesConfigure{Store: &yes}); err != nil || !s.MicroG || !s.Store {
		t.Fatalf("store on %+v %v", s, err)
	}
	if n := len(sub.C); n > 2 {
		t.Fatalf("%d services.changed events for 2 changes", n)
	}
	if a, err := c.AccountsGoogleAdd(x, proto.GoogleAccountAdd{Display: 3}); err != nil || a.Display != 3 || a.Component == "" {
		t.Fatalf("accounts.google.add %+v %v", a, err)
	}
	if _, err := c.AccountsGoogleRemove(x, proto.GoogleAccount{Email: "other@example.com"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("remove an unknown account: %v", err)
	}
	if l, err := c.AccountsGoogleRemove(x, proto.GoogleAccount{Email: "Someone@example.com"}); err != nil || len(l.Accounts) != 0 {
		t.Fatalf("accounts.google.remove %+v %v", l, err)
	}
	if s, err := c.ServicesConfigure(x, proto.ServicesConfigure{MicroG: &no}); err != nil || s.MicroG || !s.Store || s.Push != "off" {
		t.Fatalf("microg off %+v %v", s, err)
	}

	old := prototest.Default()
	old.Hello.Features = slices.DeleteFunc(old.Hello.Features, func(f string) bool { return f == proto.FeatureServices || f == proto.FeatureGoogleAccounts })
	_, c = dial(t, old)
	if _, err := c.ServicesConfigure(x, proto.ServicesConfigure{MicroG: &yes}); !proto.IsCode(err, proto.CodeUnsupported) {
		t.Fatalf("an image without the services: %v", err)
	}
}
