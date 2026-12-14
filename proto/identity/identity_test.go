package identity

import (
	"slices"
	"strings"
	"testing"
)

func TestValidateValue(t *testing.T) {
	tests := []struct {
		key, value, err string
	}{
		{"model", "Galaxy A05", ""},
		{"wifi_mac", "02:AB:cd:EF:01:23", ""},
		{"wifi_mac", "02:ab:cd:ef:01", "not a MAC"},
		{"bt_mac", "zz:zz:zz:zz:zz:zz", "not a MAC"},
		{"device", "a b", "may only contain"},
		{"build_type", "userdebug", ""},
		{"model", "a\nro.debuggable=0", "line break"},
		{"colour", "red", "unknown setting POPCAN_COLOUR"},
		{"model", strings.Repeat("x", MaxValue+1), "longer than"},
		{"serial", "", ""},
		{"max_clones", "256", ""},
		{"max_clones", "1000", "1 to 999"},
	}
	for _, tt := range tests {
		err := ValidateValue(tt.key, tt.value)
		if tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
			t.Errorf("%s=%q: err = %v, want %q", tt.key, tt.value, err, tt.err)
		}
		if err != nil && strings.Contains(err.Error(), tt.value) && tt.value != "" && tt.key != "colour" {
			t.Errorf("%s: the error repeats the value", tt.key)
		}
	}
}

func TestParse(t *testing.T) {
	vals, rest, err := Parse([]string{"POPCAN_MODEL=SM-A055F", "POPCAN_CA_CERTS=x", "POPCAN_SYSTEM_PACKAGES=off", "HOME=/"},
		[]string{"popcan.model=Galaxy A05", "popcan.wifi_mac=02:AB:CD:EF:01:23", "qemu=1"})
	if err != nil {
		t.Fatal(err)
	}
	if vals["model"] != "Galaxy A05" || vals["wifi_mac"] != "02:ab:cd:ef:01:23" || vals["wifi_ssid"] != "FizzBuzz" || !slices.Equal(rest, []string{"qemu=1"}) {
		t.Fatalf("%v %v", vals, rest)
	}
	if _, _, err := Parse(nil, []string{"popcan.colour=red"}); err == nil || !strings.Contains(err.Error(), "unknown boot argument") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateEnv(t *testing.T) {
	tests := []struct {
		env map[string]string
		ok  bool
	}{
		{map[string]string{"POPCAN_MODEL": "Pixel 8a", "POPCAN_SYSTEM_PACKAGES": "off", "POPCAN_CA_CERTS": "-----BEGIN"}, true},
		{map[string]string{"POPCAN_SYSTEM_PACKAGES": "maybe"}, false},
		{map[string]string{"POPCAN_CA_CERTS": " "}, false},
		{map[string]string{"POPCAN_COLOUR": "red"}, false},
		{map[string]string{"HOME": "/"}, false},
	}
	for i, tt := range tests {
		if err := ValidateEnv(tt.env); (err == nil) != tt.ok {
			t.Errorf("%d: err = %v", i, err)
		}
	}
}

func TestVars(t *testing.T) {
	v := Vars()
	if len(v) != len(Settings)+2 || !slices.Contains(v, "POPCAN_WIFI_MAC") || !slices.Contains(v, CACertsVar) || !slices.Contains(v, SystemPackagesVar) {
		t.Fatalf("%v", v)
	}
}

func FuzzValidateValue(f *testing.F) {
	f.Add("wifi_mac", "02:00:00:12:34:56")
	f.Add("device", "one")
	f.Fuzz(func(t *testing.T, key, value string) {
		if ValidateValue(key, value) == nil && strings.ContainsAny(value, "\r\n") {
			t.Fatal("line break accepted")
		}
	})
}
