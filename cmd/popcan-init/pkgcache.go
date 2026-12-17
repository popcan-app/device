package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	packageCache = "/data/system/package_cache"
	packageMark  = "/data/.popcan-packages"
)

var packageRoots = []string{
	"/system/app", "/system/priv-app", "/system/framework", "/system/product", "/system/system_ext", "/vendor/app", "/vendor/overlay",
}

// dropStalePackageCache removes Android's cache of parsed manifests when the
// image's packages differ from the last boot's: PackageManager compares only
// file times, and a newer image's files are often older than the cache.
func dropStalePackageCache(roots []string, cache, mark string) error {
	now, err := packagesDigest(roots)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(mark); err == nil && string(old) == now {
		return nil
	}
	if err := os.RemoveAll(cache); err != nil {
		return err
	}
	tmp := mark + ".new"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, []byte(now), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, mark)
}

func packagesDigest(roots []string) (string, error) {
	h := sha256.New()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && path == root {
				return nil
			}
			if err != nil {
				return err
			}
			if !strings.HasSuffix(path, ".apk") && !strings.HasSuffix(path, ".jar") {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(h, "%q %d %d\n", path, fi.Size(), fi.ModTime().UnixNano())
			return err
		})
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
