//go:build it && linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDamagedSystemStore(t *testing.T) {
	put := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(packagesList, systemApp+" 10024 0 "+systemAppData+" platform 3003 0 1 1 @null\n")
	put(filepath.Join(systemStore, "state.json"), "{")
	for _, d := range []string{systemAppData, systemAppData + "/files", systemStore, systemStore + "/state.json"} {
		if err := os.Chown(d, 10024, 10024); err != nil {
			t.Fatal(err)
		}
	}
	if err := applySystemPackages(true); err == nil || !strings.Contains(err.Error(), "state.json") || !strings.Contains(err.Error(), systemPackagesVar+"=off") {
		t.Errorf("a damaged store with the switch on: %v", err)
	}
	if err := applySystemPackages(false); err != nil {
		t.Fatalf("a damaged store with the switch off: %v", err)
	}
	var rep sysReport
	b, err := os.ReadFile(filepath.Join(systemMirror, "boot.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &rep); err != nil || !rep.Disabled || len(rep.Mounted) != 0 {
		t.Fatalf("report %s: %v", b, err)
	}
}
