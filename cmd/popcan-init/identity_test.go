package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIdentity(t *testing.T) {
	tests := []struct {
		name    string
		env     []string
		args    []string
		want    map[string]string
		rest    []string
		wantErr string
	}{
		{
			name: "defaults",
			args: []string{"qemu=1", "androidboot.hardware=redroid"},
			want: map[string]string{"model": "Popcan One", "build_type": "user", "wifi_ssid": "FizzBuzz"},
			rest: []string{"qemu=1", "androidboot.hardware=redroid"},
		},
		{
			name: "env and arguments, arguments win",
			env:  []string{"POPCAN_MODEL=SM-A055F", "POPCAN_MANUFACTURER=samsung", "PATH=/bin"},
			args: []string{"popcan.model=Galaxy A05", "popcan.wifi_mac=02:AB:CD:EF:01:23", "qemu=1"},
			want: map[string]string{"model": "Galaxy A05", "manufacturer": "samsung", "wifi_mac": "02:ab:cd:ef:01:23"},
			rest: []string{"qemu=1"},
		},
		{name: "unknown variable", env: []string{"POPCAN_COLOUR=red"}, wantErr: "unknown setting"},
		{name: "unknown argument", args: []string{"popcan.colour=red"}, wantErr: "unknown boot argument"},
		{name: "bad mac", env: []string{"POPCAN_BT_MAC=zz"}, wantErr: "not a MAC"},
		{name: "space in device", env: []string{"POPCAN_DEVICE=a b"}, wantErr: "may only contain"},
		{name: "line break", env: []string{"POPCAN_MODEL=a\nro.debuggable=0"}, wantErr: "line break"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vals, rest, err := identity(tt.env, tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range tt.want {
				if vals[k] != v {
					t.Errorf("%s = %q, want %q", k, vals[k], v)
				}
			}
			if !slices.Equal(rest, tt.rest) && !(len(rest) == 0 && len(tt.rest) == 0) {
				t.Errorf("rest = %q, want %q", rest, tt.rest)
			}
		})
	}
}

func TestIdentityProps(t *testing.T) {
	vals, _, err := identity([]string{"POPCAN_MODEL=Pixel 8a", "POPCAN_BRAND=google", "POPCAN_DEVICE=akita", "POPCAN_PRODUCT=akita"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	props := identityProps(vals, "16", "BP2A.250605.031.A3")
	want := []string{
		"ro.product.model=Pixel 8a",
		"ro.product.vendor.model=Pixel 8a",
		"ro.build.fingerprint=google/akita/akita:16/BP2A.250605.031.A3/1:user/release-keys",
		"ro.vendor.build.fingerprint=google/akita/akita:16/BP2A.250605.031.A3/1:user/release-keys",
		"ro.build.type=user",
		"ro.build.tags=release-keys",
		"ro.popcan.device_name=Pixel 8a",
		"ro.product.board=akita",
		"bluetooth.device.default_name=Pixel 8a",
		"ro.popcan.max_clones=256",
	}
	for _, w := range want {
		if !slices.Contains(props, w) {
			t.Errorf("missing %q", w)
		}
	}
	for _, p := range props {
		_, v, _ := strings.Cut(p, "=")
		for _, bad := range []string{"redroid", "userdebug", "test-keys"} {
			if strings.Contains(v, bad) {
				t.Errorf("%q contains %q", p, bad)
			}
		}
	}
}

func TestSerialArg(t *testing.T) {
	dir := t.TempDir()
	first := serialArg(map[string]string{"serial": ""}, dir)
	if second := serialArg(map[string]string{"serial": ""}, dir); second != first {
		t.Errorf("serial changed across boots: %s, %s", first, second)
	}
	if _, err := os.Stat(filepath.Join(dir, ".popcan-serial")); err != nil {
		t.Error(err)
	}
	if got := serialArg(map[string]string{"serial": "R58N12345"}, dir); got != "androidboot.serialno=R58N12345" {
		t.Errorf("got %s", got)
	}
}

func FuzzIdentity(f *testing.F) {
	f.Add("POPCAN_MODEL=Pixel 8a", "popcan.wifi_mac=02:00:00:12:34:56")
	f.Add("POPCAN_DEVICE=a b", "popcan.colour=red")
	f.Add("PATH=/bin", "qemu=1")
	f.Fuzz(func(t *testing.T, env, arg string) {
		vals, _, err := identity([]string{env}, []string{arg})
		if err != nil {
			return
		}
		for _, p := range identityProps(vals, "16", "BP2A") {
			if strings.ContainsAny(p, "\n\r") {
				t.Fatalf("line break in %q", p)
			}
		}
	})
}
