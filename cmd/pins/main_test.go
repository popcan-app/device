package main

import (
	"os"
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
	if got["SYSTEM_IMAGE_ZIP_ARM64"] != "arm64-v8a-"+p.SystemImage.Release+".zip" || got["CHROMIUM_VERSION"] == "" {
		t.Fatalf("args: %v", got)
	}
}

func TestRejects(t *testing.T) {
	good, err := os.ReadFile("../../versions/16.yaml")
	if err != nil {
		t.Fatal(err)
	}
	digest := "@sha256:7b1e389bd15f37af3bcd06138f5b2ffa7cfba4332bd5ef54c53e99c2f160a15b"
	for name, edit := range map[string]func(string) string{
		"unknown field":  func(s string) string { return s + "\nextra: 1\n" },
		"unpinned image": func(s string) string { return strings.Replace(s, digest, "", 1) },
		"short checksum": func(s string) string { return strings.Replace(s, "0fb156b792e67e71", "0fb1", 1) },
		"missing arch":   func(s string) string { return strings.Replace(s, "    arm64: 3c96", "    #arm64: 3c96", 1) },
		"bad version":    func(s string) string { return strings.Replace(s, "version: 159.0.8154.58", "version: 159 0", 1) },
		"two documents":  func(s string) string { return s + "\n---\nredroid: {}\n" },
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
