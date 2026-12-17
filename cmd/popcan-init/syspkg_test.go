package main

import (
	"path"
	"strings"
	"testing"
)

const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseSystemState(t *testing.T) {
	ok := `{"version":1,"packages":[{"id":"0123456789abcdef","package":"com.example.app","state":"active","files":[` +
		`{"name":"base.apk","sha256":"` + sha + `","size":10},{"name":"split_config.xxhdpi.apk","sha256":"` + sha + `","size":1},` +
		`{"name":"lib/arm64/libx.so","sha256":"` + sha + `","size":2}]}]}`
	if s, err := parseSystemState([]byte(ok)); err != nil || len(s.Packages) != 1 || len(s.Packages[0].Files) != 3 {
		t.Fatalf("valid state: %v %+v", err, s)
	}
	pkg := func(id, name, state, files string) string {
		return `{"id":"` + id + `","package":"` + name + `","state":"` + state + `","files":[` + files + `]}`
	}
	base := `{"name":"base.apk","sha256":"` + sha + `","size":1}`
	bad := map[string]string{
		"version":        `{"version":2,"packages":[]}`,
		"unknown field":  `{"version":1,"packages":[],"x":1}`,
		"trailing":       `{"version":1,"packages":[]} {}`,
		"bad id":         `{"version":1,"packages":[` + pkg("0123", "com.example.app", "active", base) + `]}`,
		"repeated id":    `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", base) + `,` + pkg("0123456789abcdef", "a.c", "active", base) + `]}`,
		"package twice":  `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", base) + `,` + pkg("1123456789abcdef", "a.b", "pending-install", base) + `]}`,
		"system app":     `{"version":1,"packages":[` + pkg("0123456789abcdef", "app.popcan.device", "active", base) + `]}`,
		"bad package":    `{"version":1,"packages":[` + pkg("0123456789abcdef", "../x", "active", base) + `]}`,
		"bad state":      `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "on", base) + `]}`,
		"no base":        `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", `{"name":"split_a.apk","sha256":"`+sha+`","size":1}`) + `]}`,
		"traversal":      `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", base+`,{"name":"../../system/x.apk","sha256":"`+sha+`","size":1}`) + `]}`,
		"lib elsewhere":  `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", base+`,{"name":"lib/arm/libx.so","sha256":"`+sha+`","size":1}`) + `]}`,
		"bad hash":       `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", `{"name":"base.apk","sha256":"zz","size":1}`) + `]}`,
		"negative size":  `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", `{"name":"base.apk","sha256":"`+sha+`","size":-1}`) + `]}`,
		"repeated file":  `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", base+","+base) + `]}`,
		"too large":      `{"version":1,"packages":[]}` + strings.Repeat(" ", maxSystemState),
		"not json":       `nope`,
		"empty packages": `{"version":1,"packages":[` + pkg("0123456789abcdef", "a.b", "active", "") + `]}`,
	}
	for name, in := range bad {
		if _, err := parseSystemState([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBundledPackagesAreNeverMounted(t *testing.T) {
	for pkg, want := range map[string]bool{"com.google.android.gms": false, "com.android.vending": false, "app.popcan.store": false, "com.example.app": true} {
		for _, state := range []string{"pending-install", "active", "pending-remove"} {
			if got := (sysPackage{Package: pkg, State: state}).mounted(); got != (want && state != "pending-remove") {
				t.Errorf("%s %s: mounted %v", pkg, state, got)
			}
		}
	}
}

func TestPackageUID(t *testing.T) {
	list := []byte("com.android.shell 2000 0 /data/user_de/0/com.android.shell platform:privapp:targetSdkVersion=36 3003 0 36 1 @null\n" +
		"app.popcan.device 10024 0 /data/user_de/0/app.popcan.device platform:privapp:targetSdkVersion=36 3003 0 1 1 @null\n" +
		"bad.uid x 0 /data\n")
	for _, c := range []struct {
		pkg string
		uid int
		ok  bool
	}{{"app.popcan.device", 10024, true}, {"com.android.shell", 0, false}, {"bad.uid", 0, false}, {"missing.app", 0, false}} {
		uid, ok := packageUID(list, c.pkg)
		if uid != c.uid || ok != c.ok {
			t.Errorf("%s: %d %v", c.pkg, uid, ok)
		}
	}
}

func TestSystemPackagesMode(t *testing.T) {
	for _, c := range []struct {
		env []string
		on  bool
		err bool
	}{{nil, true, false}, {[]string{"POPCAN_SYSTEM_PACKAGES=off"}, false, false}, {[]string{"POPCAN_SYSTEM_PACKAGES=on"}, true, false}, {[]string{"POPCAN_SYSTEM_PACKAGES=no"}, false, true}} {
		on, err := systemPackagesMode(c.env)
		if on != c.on || (err != nil) != c.err {
			t.Errorf("%v: %v %v", c.env, on, err)
		}
	}
}

func FuzzParseSystemState(f *testing.F) {
	f.Add([]byte(`{"version":1,"packages":[{"id":"0123456789abcdef","package":"a.b","state":"active","files":[{"name":"base.apk","sha256":"` + sha + `","size":1}]}]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s, err := parseSystemState(b)
		if err != nil {
			return
		}
		for _, p := range s.Packages {
			for _, fl := range p.Files {
				if path.Clean(fl.Name) != fl.Name || strings.HasPrefix(fl.Name, "/") || strings.HasPrefix(fl.Name, "../") {
					t.Fatalf("accepted %q", fl.Name)
				}
			}
		}
	})
}
