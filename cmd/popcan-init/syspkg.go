package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	popid "github.com/popcan-app/device/proto/identity"
)

const (
	systemPackagesVar = popid.SystemPackagesVar
	systemApp         = "app.popcan.device"
	systemStore       = "/data/user_de/0/" + systemApp + "/files/system-packages"
	systemMirror      = "/dev/.popcan-system-packages"
	maxSystemState    = 1 << 20
	maxSystemPackages = 32
	maxSystemFiles    = 256
	maxSystemFileSize = 4 << 30
)

var (
	sysIDRE      = regexp.MustCompile(`^[0-9a-f]{16}$`)
	sysPackageRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	sysFileRE    = regexp.MustCompile(`^(base\.apk|split_[A-Za-z0-9._-]{1,200}\.apk|lib/(arm64|x86_64)/[A-Za-z0-9._+-]{1,200}\.so)$`)
	sysSHA256RE  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type sysFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type sysPackage struct {
	ID      string    `json:"id"`
	Package string    `json:"package"`
	State   string    `json:"state"`
	Files   []sysFile `json:"files"`
}

type sysState struct {
	Version  int          `json:"version"`
	Packages []sysPackage `json:"packages"`
}

// bundledApps are part of the image; a copy staged on an older image is removed.
var bundledApps = []string{"com.google.android.gms", "com.android.vending", "app.popcan.store"}

func (p sysPackage) mounted() bool {
	return (p.State == "pending-install" || p.State == "active") && !slices.Contains(bundledApps, p.Package)
}

// systemPackagesMode reads POPCAN_SYSTEM_PACKAGES: on (the default) or off.
func systemPackagesMode(env []string) (bool, error) {
	v := "on"
	for _, e := range env {
		if s, ok := strings.CutPrefix(e, systemPackagesVar+"="); ok {
			v = s
		}
	}
	switch v {
	case "on", "":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("%s must be on or off", systemPackagesVar)
}

// parseSystemState decodes and validates the state.json the system app
// keeps in its system package store.
func parseSystemState(b []byte) (sysState, error) {
	var s sysState
	if len(b) > maxSystemState {
		return s, errors.New("state.json is too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return s, fmt.Errorf("state.json: %w", err)
	}
	if d.More() {
		return s, errors.New("state.json: trailing data")
	}
	if s.Version != 1 {
		return s, fmt.Errorf("state.json: version %d", s.Version)
	}
	if len(s.Packages) > maxSystemPackages {
		return s, fmt.Errorf("state.json: more than %d packages", maxSystemPackages)
	}
	ids, pkgs := map[string]bool{}, map[string]bool{}
	for i, p := range s.Packages {
		if !sysIDRE.MatchString(p.ID) || ids[p.ID] {
			return s, fmt.Errorf("state.json: package %d: bad or repeated id", i)
		}
		ids[p.ID] = true
		if len(p.Package) > 255 || !sysPackageRE.MatchString(p.Package) || p.Package == systemApp {
			return s, fmt.Errorf("state.json: package %d: bad package name", i)
		}
		switch p.State {
		case "pending-install", "active", "pending-remove":
		default:
			return s, fmt.Errorf("state.json: package %d: bad state", i)
		}
		if p.mounted() {
			if pkgs[p.Package] {
				return s, fmt.Errorf("state.json: %s is mounted twice", p.Package)
			}
			pkgs[p.Package] = true
		}
		if len(p.Files) == 0 || len(p.Files) > maxSystemFiles {
			return s, fmt.Errorf("state.json: package %d: 1 to %d files", i, maxSystemFiles)
		}
		names, base := map[string]bool{}, 0
		for _, f := range p.Files {
			if !sysFileRE.MatchString(f.Name) || names[f.Name] || !sysSHA256RE.MatchString(f.SHA256) || f.Size < 0 || f.Size > maxSystemFileSize {
				return s, fmt.Errorf("state.json: package %d: bad file entry", i)
			}
			names[f.Name] = true
			if f.Name == "base.apk" {
				base++
			}
		}
		if base != 1 {
			return s, fmt.Errorf("state.json: package %d: no base.apk", i)
		}
	}
	return s, nil
}

// packageUID finds a package's uid in /data/system/packages.list.
func packageUID(list []byte, pkg string) (int, bool) {
	sc := bufio.NewScanner(bytes.NewReader(list))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 || f[0] != pkg {
			continue
		}
		uid, err := strconv.Atoi(f[1])
		if err != nil || uid < 10000 {
			return 0, false
		}
		return uid, true
	}
	return 0, false
}

// systemDirName is the directory a package gets under /system/priv-app.
func systemDirName(id string) string { return "user-" + id }
