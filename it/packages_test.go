//go:build it && linux

package it

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const fixturePkg = "app.popcan.fixture"

func TestInstallBundles(t *testing.T) {
	phase(t, "")
	for _, c := range []struct{ file, format string }{{"fixture.xapk", "xapk"}, {"fixture.apks", "apks"}} {
		t.Run(c.format, func(t *testing.T) {
			ctx := ctxFor(t, 3*time.Minute)
			r, err := install(ctx, filepath.Join(assets, "fixtures", c.file), "it-"+c.format, false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _, _ = dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: fixturePkg}) })
			if r.Package != fixturePkg || r.Format != c.format || !slices.Contains(r.Splits, abiSplit()) || !slices.Contains(r.Splits, "config.xxhdpi") {
				t.Fatalf("installed %s %s splits %v", r.Package, r.Format, r.Splits)
			}
			if c.format == "xapk" && r.Obb != 1 {
				t.Fatalf("xapk obb files %d", r.Obb)
			}
			l, err := dev.PackagesList(ctx, proto.PackagesList{})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(l.Packages, func(p proto.InstalledPackage) bool { return p.Package == fixturePkg && p.VersionCode == 1 }) {
				t.Fatal("packages.list lacks the fixture")
			}
			if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: fixturePkg}); err != nil {
				t.Fatalf("uninstall: %v", err)
			}
		})
	}
}

func TestInstallGrants(t *testing.T) {
	phase(t, "")
	got := probePerms(t, "WRITE_SECURE_SETTINGS", "READ_LOGS", "SYSTEM_ALERT_WINDOW", "FAKE_PACKAGE_SIGNATURE", "CAMERA", "ACCESS_BACKGROUND_LOCATION", "READ_SMS")
	for _, c := range []struct {
		perm string
		want bool
	}{
		{"WRITE_SECURE_SETTINGS", false},
		{"READ_LOGS", false},
		{"SYSTEM_ALERT_WINDOW", false},
		{"FAKE_PACKAGE_SIGNATURE", false},
		{"CAMERA", true},
		{"ACCESS_BACKGROUND_LOCATION", true},
		{"READ_SMS", true},
	} {
		if got[c.perm] != c.want {
			t.Errorf("%s granted %v, want %v", c.perm, got[c.perm], c.want)
		}
	}
}

func fakeCertSHA(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(assets, "probe-strings.xml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`name="fake_signature"[^>]*>([0-9a-f]+)<`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no fake_signature in the probe's strings")
	}
	der, err := hex.DecodeString(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(der)
	return hex.EncodeToString(s[:])
}

func TestAppsCannotFakeTheirSignature(t *testing.T) {
	phase(t, "")
	if seenCert(t, probePkg) == fakeCertSHA(t) {
		t.Fatal("the certificate the probe names in its meta-data is shown as its own")
	}
}

func TestRestartHello(t *testing.T) {
	phase(t, "restart")
	st, err := dev.DeviceState(ctxFor(t, 30*time.Second))
	if err != nil || !st.Ready {
		t.Fatalf("device.state after restart: %v", err)
	}
}
