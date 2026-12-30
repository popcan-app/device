//go:build it && linux

package it

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func inside(t *testing.T) map[string]string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	prefix := "PROBE inside " + probe(t, 0, url.Values{"inside": {""}}) + " "
	got := strings.TrimPrefix(probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, 60*time.Second), prefix)
	t.Log(got)
	seen := map[string]string{}
	for _, f := range strings.Fields(got) {
		name, value, _ := strings.Cut(f, "=")
		seen[name] = value
	}
	if seen["exit"] != "0" {
		t.Fatalf("probe: %q", got)
	}
	return seen
}

func TestAppsSeeNoDebugBuild(t *testing.T) {
	phase(t, "")
	seen := inside(t)
	for name, want := range map[string]string{
		"ro.debuggable": "0", "ro.build.type": "user", "ro.build.tags": "release-keys", "ro.adb.secure": "1",
		"service.adb.root": "", "init.svc.adbd": "", "persist.sys.usb.config": "none", "adb": "0", "probes": "13",
		"setprop": "0", "wrap": "0", "intercept": "13",
	} {
		if seen[name] != want {
			t.Errorf("%s: %q, want %q", name, seen[name], want)
		}
	}
}

func TestInstallOfAnOlderVersion(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: fixturePkg}) })
	if _, err := install(ctx, filepath.Join(assets, "fixtures", "fixture-v2.apk"), "it-newer", false); err != nil {
		t.Fatal(err)
	}
	if err := upload(ctx, filepath.Join(assets, "fixtures", "fixture.apk"), "it-older"); err != nil {
		t.Fatal(err)
	}
	if _, err := installUploads(ctx, proto.InstallRequest{Uploads: []string{"it-older"}}); err == nil || !strings.HasSuffix(err.Error(), "downgrade") {
		t.Fatalf("an older version without downgrade: %v", err)
	}
	r, err := installUploads(ctx, proto.InstallRequest{Uploads: []string{"it-older"}, Downgrade: true})
	if err != nil {
		t.Fatalf("an older version with downgrade: %v", err)
	}
	if r.VersionCode != 1 {
		t.Fatalf("version %d after the downgrade", r.VersionCode)
	}
}

func TestAppsGetNoProcfsOfTheirOwn(t *testing.T) {
	phase(t, "")
	seen := inside(t)
	for name, want := range map[string]string{"userns": "1", "clone": "1", "clone3": "38", "mount": "1", "fsopen": "1", "procfs": "200"} {
		if seen[name] != want {
			t.Errorf("%s: errno %q, want %q", name, seen[name], want)
		}
	}
}
