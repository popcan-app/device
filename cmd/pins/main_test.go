package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestVersionsFile(t *testing.T) {
	data, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	args, err := p.args()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range args {
		got[a[0]] = a[1]
	}
	if got["SYSTEM_IMAGE_ZIP_ARM64"] != "arm64-v8a-"+p.SystemImage.Release+".zip" || got["CHROMIUM_VERSION"] == "" || got["CHROMIUM_RELEASE"] != p.Chromium.Release {
		t.Fatalf("args: %v", got)
	}
}

func TestRejects(t *testing.T) {
	good, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parse(good)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(string) string{
		"unknown field": func(s string) string { return s + "\nextra: 1\n" },
		"unpinned image": func(s string) string {
			return strings.SplitAfter(s, "@sha256:")[0] + "short\n" + strings.SplitN(s, "\n", 7)[6]
		},
		"short checksum": func(s string) string {
			return strings.Replace(s, parsed.Chromium.SHA256.AMD64, parsed.Chromium.SHA256.AMD64[:8], 1)
		},
		"missing arch": func(s string) string {
			return strings.Replace(s, "    arm64: "+parsed.Chromium.SHA256.ARM64, "    #arm64: "+parsed.Chromium.SHA256.ARM64, 1)
		},
		"bad version": func(s string) string {
			return strings.Replace(s, "version: "+parsed.Chromium.Version, "version: 159 0", 1)
		},
		"missing release": func(s string) string {
			return strings.Replace(s, "  release: "+parsed.Chromium.Release+"\n", "", 1)
		},
		"legacy release differs from version": func(s string) string {
			return strings.Replace(s, "  release: "+parsed.Chromium.Release+"\n", "  release: 160.0.8195.1\n", 1)
		},
		"chromium version with a v": func(s string) string {
			return strings.Replace(s, "version: "+parsed.Chromium.Version, "version: v"+parsed.Chromium.Version, 1)
		},
		"chromium version with three parts": func(s string) string {
			return strings.Replace(s, "version: "+parsed.Chromium.Version, "version: 160.0.8195", 1)
		},
		"short services certificate": func(s string) string {
			return strings.Replace(s, parsed.Services.Cert, parsed.Services.Cert[:40], 1)
		},
		"missing vending checksum": func(s string) string {
			return strings.Replace(s, "    arm64: "+parsed.Services.VendingSHA256.ARM64, "", 1)
		},
		"missing store certificate": func(s string) string {
			return strings.Replace(s, "  cert-sha256: "+parsed.Store.Cert, "", 1)
		},
		"branch instead of a store commit": func(s string) string {
			return strings.Replace(s, parsed.Store.Commit, "main", 1)
		},
		"two documents": func(s string) string { return s + "\n---\nredroid: {}\n" },
	} {
		t.Run(name, func(t *testing.T) {
			p, err := parse([]byte(edit(string(good))))
			if err == nil {
				_, err = p.args()
			}
			if err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestChromiumRelease(t *testing.T) {
	good, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parse(good)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		parsed.Chromium.Version: true,
		"v1.0.0":                true,
		"v0.0.0":                true,
		"v12.34.567":            true,
		"":                      false,
		"1.0.0":                 false,
		"v1.0":                  false,
		"v1.0.0.0":              false,
		"v01.0.0":               false,
		"V1.0.0":                false,
		"v1.0.0-rc.1":           false,
		"160.0.8195":            false,
		"160.0.8195.35a":        false,
		"v1.0.0/../x":           false,
		"latest":                false,
		"'v1.0.0'":              false,
	}
	for release, ok := range cases {
		t.Run(release, func(t *testing.T) {
			text := strings.Replace(string(good), "release: "+parsed.Chromium.Release+"\n", "release: \""+release+"\"\n", 1)
			p, err := parse([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			args, err := p.args()
			if (err == nil) != ok {
				t.Fatalf("release %q: err %v", release, err)
			}
			if ok && !slices.Contains(args, [2]string{"CHROMIUM_RELEASE", release}) {
				t.Fatalf("release %q not printed: %v", release, args)
			}
		})
	}
}

func TestDockerfileBaseMatches(t *testing.T) {
	data, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	df, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(df), "\nARG REDROID_IMAGE="+p.Redroid.Image+"\n") {
		t.Fatal("the Dockerfile's REDROID_IMAGE default differs from redroid.image in versions/16.yaml")
	}
}

func TestNoticeNamesBundledReleases(t *testing.T) {
	data, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"../../NOTICE", "../../docs/SOURCE.md"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{p.Services.Version, p.Services.Commit, p.Store.Version, p.Store.Commit, "GPL-3.0"} {
			if !strings.Contains(string(text), want) {
				t.Errorf("%s does not name %s", file, want)
			}
		}
	}
}

func TestEveryArgumentReachesTheDockerfile(t *testing.T) {
	data, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	args, err := p.args()
	if err != nil {
		t.Fatal(err)
	}
	df, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range args {
		if !regexp.MustCompile(`(?m)^ARG ` + a[0] + `(=|$)`).Match(df) {
			t.Errorf("the Dockerfile has no ARG %s", a[0])
		}
	}
}

func TestNoticeNamesEveryLicenceText(t *testing.T) {
	notice, err := os.ReadFile("../../NOTICE")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range regexp.MustCompile(`LICENSES/[\w.-]+\.txt`).FindAllString(string(notice), -1) {
		if _, err := os.Stat("../../" + name); err != nil {
			t.Errorf("NOTICE names a missing text: %v", err)
		}
	}
	files, err := os.ReadDir("../../LICENSES")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.Contains(string(notice), "LICENSES/"+f.Name()) {
			t.Errorf("NOTICE does not name LICENSES/%s", f.Name())
		}
	}
}
