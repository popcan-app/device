package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPackageCacheGoesWithTheImage(t *testing.T) {
	dir := t.TempDir()
	root, cache, mark := filepath.Join(dir, "priv-app"), filepath.Join(dir, "package_cache"), filepath.Join(dir, "mark")
	apk := filepath.Join(root, "App", "App.apk")
	built := time.Now().Add(-48 * time.Hour)
	write := func(content string, at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(apk), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(apk, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(apk, at, at); err != nil {
			t.Fatal(err)
		}
	}
	boot := func(kept bool) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(cache, "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := dropStalePackageCache([]string{root, filepath.Join(dir, "absent")}, cache, mark); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(cache); errors.Is(err, fs.ErrNotExist) == kept {
			t.Fatalf("cache kept: %v, want %v", !kept, kept)
		}
	}
	write("one", built)
	boot(false)
	boot(true)
	write("two", built.Add(time.Hour))
	boot(false)
	boot(true)
	write("three", built.Add(time.Hour))
	boot(false)
	if err := os.Remove(apk); err != nil {
		t.Fatal(err)
	}
	boot(false)
	boot(true)
}
