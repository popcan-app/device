//go:build it && linux

package it

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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

func probeSignatures(t *testing.T) (string, string) {
	t.Helper()
	since := time.Now().UnixMilli()
	probe(t, 0, url.Values{"signatures": {""}})
	line := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE signatures "+probePkg+" ") }, 30*time.Second)
	m := regexp.MustCompile(`signatures=([0-9a-f]{64}) signingInfo=([0-9a-f]{64})`).FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("probe signatures line has no digests")
	}
	return m[1], m[2]
}

func TestSignatureOverride(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, time.Minute)
	fake := fakeCertSHA(t)
	a, b := probeSignatures(t)
	if a != b || a == fake {
		t.Fatalf("before the override the probe must see its own certificate")
	}
	st, err := dev.SignaturesSet(ctx, proto.SignaturesSet{Enabled: true, Packages: []string{probePkg}})
	if err != nil {
		t.Fatalf("signatures.set: %v", err)
	}
	if !st.Available || !st.Enabled || st.Active || !st.RestartRequired {
		t.Fatalf("state %+v", st)
	}
	if !slices.ContainsFunc(st.Packages, func(p proto.SignaturePackage) bool { return p.Package == probePkg && p.Chosen && p.Granted }) {
		t.Fatalf("probe not chosen and granted: %+v", st.Packages)
	}
}

func TestRestartSignatureOverride(t *testing.T) {
	phase(t, "restart")
	ctx := ctxFor(t, time.Minute)
	st, err := dev.SignaturesState(ctx)
	if err != nil || !st.Enabled || !st.Active || st.RestartRequired {
		t.Fatalf("state after restart %+v: %v", st, err)
	}
	fake := fakeCertSHA(t)
	a, b := probeSignatures(t)
	if a != fake || b != fake {
		t.Fatal("with the override active the probe must see the fake certificate")
	}
	list, err := dev.PackagesList(ctx, proto.PackagesList{})
	if err != nil {
		t.Fatalf("packages.list: %v", err)
	}
	i := slices.IndexFunc(list.Packages, func(p proto.InstalledPackage) bool { return p.Package == probePkg })
	if i < 0 || len(list.Packages[i].Signers) != 1 || list.Packages[i].Signers[0] == fake {
		t.Fatalf("packages.list must report the probe's own certificate, not the fake one: %+v", list.Packages)
	}
	own := list.Packages[i].Signers[0]
	if _, err := dev.SignaturesRevoke(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatalf("signatures.revoke: %v", err)
	}
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	if a, _ := probeSignatures(t); a != own {
		t.Fatal("after revoke the probe must see the certificate packages.list reported")
	}
	st, err = dev.SignaturesSet(ctx, proto.SignaturesSet{Enabled: false})
	if err != nil || st.Enabled || !st.RestartRequired {
		t.Fatalf("signatures.set off %+v: %v", st, err)
	}
}

func TestRestartHello(t *testing.T) {
	phase(t, "restart")
	st, err := dev.DeviceState(ctxFor(t, 30*time.Second))
	if err != nil || !st.Ready {
		t.Fatalf("device.state after restart: %v", err)
	}
}
