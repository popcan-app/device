//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

const (
	privApp       = "/system/priv-app"
	packagesList  = "/data/system/packages.list"
	systemAppData = "/data/user_de/0/" + systemApp
	systemHint    = systemPackagesVar + "=off boots without system packages, and Android then deletes their data"
)

type sysReport struct {
	Disabled bool       `json:"disabled,omitempty"`
	Mounted  []sysEntry `json:"mounted"`
	Removed  []sysEntry `json:"removed"`
}

type sysEntry struct {
	ID      string `json:"id"`
	Package string `json:"package"`
}

// applySystemPackages mounts the system packages the system app staged
// into a mirror of /system/priv-app, deletes those marked for removal and
// leaves a report in /dev/.popcan-system-packages/boot.json.
func applySystemPackages(on bool) error {
	rep := sysReport{Mounted: []sysEntry{}, Removed: []sysEntry{}}
	if !on {
		rep.Disabled = true
		return writeSystemReport(rep)
	}
	st, ok, err := loadSystemState()
	if err != nil {
		return fmt.Errorf("%w; %s", err, systemHint)
	}
	if !ok {
		return nil
	}
	var mount []sysPackage
	for _, p := range st.Packages {
		if p.mounted() {
			if err := verifySystemPackage(p); err != nil {
				return fmt.Errorf("%s (%s): %w; %s", p.Package, p.ID, err, systemHint)
			}
			mount = append(mount, p)
			continue
		}
		if err := removeSystemPackage(p.ID); err != nil {
			return err
		}
		rep.Removed = append(rep.Removed, sysEntry{p.ID, p.Package})
	}
	if len(mount) > 0 {
		if err := mirrorPrivApp(mount); err != nil {
			return err
		}
		for _, p := range mount {
			rep.Mounted = append(rep.Mounted, sysEntry{p.ID, p.Package})
		}
	}
	return writeSystemReport(rep)
}

func loadSystemState() (sysState, bool, error) {
	if _, err := os.Lstat(systemStore); errors.Is(err, fs.ErrNotExist) {
		return sysState{}, false, nil
	}
	list, err := os.ReadFile(packagesList)
	if err != nil {
		return sysState{}, false, fmt.Errorf("system packages: %w", err)
	}
	uid, ok := packageUID(list, systemApp)
	if !ok {
		return sysState{}, false, errors.New("system packages: no uid for " + systemApp + " in " + packagesList)
	}
	for _, d := range []string{systemAppData, systemAppData + "/files", systemStore} {
		if err := ownedBy(d, uid, true); err != nil {
			return sysState{}, false, fmt.Errorf("system packages: %w", err)
		}
	}
	path := filepath.Join(systemStore, "state.json")
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return sysState{}, false, nil
	}
	if err := ownedBy(path, uid, false); err != nil {
		return sysState{}, false, fmt.Errorf("system packages: %w", err)
	}
	f, err := os.Open(path)
	if err != nil {
		return sysState{}, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSystemState+1))
	if err != nil {
		return sysState{}, false, err
	}
	st, err := parseSystemState(b)
	if err != nil {
		return sysState{}, false, fmt.Errorf("system packages: %w", err)
	}
	return st, true, nil
}

func ownedBy(path string, uid int, dir bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	s, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || int(s.Uid) != uid {
		return fmt.Errorf("%s is not owned by %s", path, systemApp)
	}
	if fi.Mode()&0o002 != 0 || (fi.Mode()&0o020 != 0 && int(s.Gid) != uid) {
		return fmt.Errorf("%s is writable by others", path)
	}
	if dir != fi.IsDir() || (!dir && !fi.Mode().IsRegular()) {
		return fmt.Errorf("%s has the wrong type", path)
	}
	return nil
}

// verifySystemPackage checks that the package's directory holds exactly
// its files, world-readable and with the recorded sizes and hashes.
func verifySystemPackage(p sysPackage) error {
	dir := filepath.Join(systemStore, p.ID)
	want := map[string]sysFile{}
	for _, f := range p.Files {
		want[f.Name] = f
	}
	seen := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Mode()&0o022 != 0 {
			return fmt.Errorf("%s is writable by others", rel)
		}
		if d.IsDir() {
			if rel != "." && rel != "lib" && rel != "lib/arm64" && rel != "lib/x86_64" {
				return fmt.Errorf("unexpected directory %s", rel)
			}
			if fi.Mode()&0o005 != 0o005 {
				return fmt.Errorf("%s is not readable by Android", rel)
			}
			return nil
		}
		f, ok := want[rel]
		if !ok || !fi.Mode().IsRegular() {
			return fmt.Errorf("unexpected file %s", rel)
		}
		if fi.Mode()&0o004 == 0 {
			return fmt.Errorf("%s is not readable by Android", rel)
		}
		if fi.Size() != f.Size {
			return fmt.Errorf("%s has another size", rel)
		}
		sum, err := fileSHA256(path)
		if err != nil {
			return err
		}
		if sum != f.SHA256 {
			return fmt.Errorf("%s has another checksum", rel)
		}
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(want) {
		return errors.New("files are missing")
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// removeSystemPackage deletes a package's files and the caches Android
// keeps for its directory name, so nothing of it is left after this boot.
func removeSystemPackage(id string) error {
	if err := os.RemoveAll(filepath.Join(systemStore, id)); err != nil {
		return err
	}
	name := systemDirName(id)
	for _, pattern := range []string{"/data/system/package_cache/*/" + name + "-*", "/data/dalvik-cache/*/system@priv-app@" + name + "@*"} {
		matches, _ := filepath.Glob(pattern)
		for _, m := range matches {
			if err := os.RemoveAll(m); err != nil {
				return err
			}
		}
	}
	return nil
}

// mirrorPrivApp binds a copy of /system/priv-app over the original: every
// entry of the original bound onto an empty one, plus a directory per
// system package bound read-only from the store.
func mirrorPrivApp(pkgs []sysPackage) error {
	mirror := filepath.Join(systemMirror, "priv-app")
	if err := os.MkdirAll(mirror, 0o755); err != nil {
		return err
	}
	live, err := os.ReadDir(privApp)
	if err != nil {
		return err
	}
	before, err := dirSizes(privApp, live)
	if err != nil {
		return err
	}
	for _, e := range live {
		src, dst := filepath.Join(privApp, e.Name()), filepath.Join(mirror, e.Name())
		switch t := e.Type(); {
		case t&fs.ModeSymlink != 0:
			target, err := os.Readlink(src)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, dst); err != nil {
				return err
			}
			continue
		case t.IsDir():
			if err := os.Mkdir(dst, 0o755); err != nil {
				return err
			}
		default:
			if err := os.WriteFile(dst, nil, 0o644); err != nil {
				return err
			}
		}
		if err := syscall.Mount(src, dst, "", syscall.MS_BIND, ""); err != nil {
			return fmt.Errorf("bind %s: %w", src, err)
		}
	}
	for _, p := range pkgs {
		name := systemDirName(p.ID)
		if slices.ContainsFunc(live, func(e fs.DirEntry) bool { return e.Name() == name }) {
			return fmt.Errorf("%s already exists", filepath.Join(privApp, name))
		}
		dst := filepath.Join(mirror, name)
		if err := os.Mkdir(dst, 0o755); err != nil {
			return err
		}
		if err := bindReadOnly(filepath.Join(systemStore, p.ID), dst, 0); err != nil {
			return err
		}
	}
	if err := bindReadOnly(mirror, privApp, syscall.MS_REC); err != nil {
		return err
	}
	after, err := dirSizes(privApp, live)
	if err == nil && !maps.Equal(before, after) {
		err = errors.New("the mirror doesn't show the image's apps")
	}
	if err != nil {
		_ = syscall.Unmount(privApp, syscall.MNT_DETACH)
		return fmt.Errorf("%s: %w", privApp, err)
	}
	return nil
}

func dirSizes(root string, entries []fs.DirEntry) (map[string]int, error) {
	sizes := map[string]int{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		children, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil {
			return nil, err
		}
		sizes[e.Name()] = len(children)
	}
	return sizes, nil
}

func bindReadOnly(src, dst string, flags uintptr) error {
	if err := syscall.Mount(src, dst, "", syscall.MS_BIND|flags, ""); err != nil {
		return fmt.Errorf("bind %s on %s: %w", src, dst, err)
	}
	if err := syscall.Mount(src, dst, "", syscall.MS_BIND|syscall.MS_REMOUNT|syscall.MS_RDONLY, ""); err != nil {
		return fmt.Errorf("remount %s read-only: %w", dst, err)
	}
	return nil
}

func writeSystemReport(r sysReport) error {
	if err := os.MkdirAll(systemMirror, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(r)
	path := filepath.Join(systemMirror, "boot.json")
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Chmod(path, 0o644)
}
