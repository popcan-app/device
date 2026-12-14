package identity

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	EnvPrefix         = "POPCAN_"
	ArgPrefix         = "popcan."
	CACertsVar        = "POPCAN_CA_CERTS"
	SystemPackagesVar = "POPCAN_SYSTEM_PACKAGES"
	MaxCACerts        = 32
	MaxValue          = 4096
)

type Setting struct {
	Key     string
	Default string
}

var Settings = []Setting{
	{"manufacturer", "Popcan"},
	{"brand", "popcan"},
	{"model", "Popcan One"},
	{"device", "one"},
	{"product", "popcan_one"},
	{"board", ""},
	{"device_name", ""},
	{"build_id", ""},
	{"incremental", "1"},
	{"build_type", "user"},
	{"build_tags", "release-keys"},
	{"build_user", "popcan"},
	{"build_host", "popcan"},
	{"fingerprint", ""},
	{"serial", ""},
	{"wifi_mac", ""},
	{"bt_mac", ""},
	{"wifi_ssid", "FizzBuzz"},
	{"max_clones", "256"},
}

var (
	macKeys      = []string{"wifi_mac", "bt_mac"}
	codenameKeys = []string{"brand", "device", "product", "build_id", "incremental", "build_type", "build_tags"}
)

func Known(key string) bool {
	return slices.ContainsFunc(Settings, func(s Setting) bool { return s.Key == key })
}

func Var(key string) string { return EnvPrefix + strings.ToUpper(key) }

func Vars() []string {
	out := make([]string, 0, len(Settings)+2)
	for _, s := range Settings {
		out = append(out, Var(s.Key))
	}
	return append(out, CACertsVar, SystemPackagesVar)
}

func ValidCodename(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func ValidMAC(s string) bool {
	if len(s) != 17 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i%3 == 2 {
			if c != ':' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func Normalize(key, value string) string {
	if slices.Contains(macKeys, key) {
		return strings.ToLower(value)
	}
	return value
}

func ValidateValue(key, value string) error {
	if !Known(key) {
		return fmt.Errorf("unknown setting %s", Var(key))
	}
	if strings.ContainsAny(value, "\n\r") {
		return fmt.Errorf("%s contains a line break", key)
	}
	if len(value) > MaxValue {
		return fmt.Errorf("%s is longer than %d bytes", key, MaxValue)
	}
	value = Normalize(key, value)
	if value == "" {
		return nil
	}
	if slices.Contains(macKeys, key) && !ValidMAC(value) {
		return fmt.Errorf("%s is not a MAC address like 02:00:00:12:34:56", key)
	}
	if slices.Contains(codenameKeys, key) && !ValidCodename(value) {
		return fmt.Errorf("%s may only contain letters, digits, '.', '_' and '-'", key)
	}
	if key == "max_clones" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 999 {
			return fmt.Errorf("%s must be 1 to 999", key)
		}
	}
	return nil
}

func ValidateSystemPackages(value string) error {
	if value != "on" && value != "off" {
		return fmt.Errorf("%s must be on or off", SystemPackagesVar)
	}
	return nil
}

func Parse(env, args []string) (map[string]string, []string, error) {
	vals := map[string]string{}
	for _, s := range Settings {
		vals[s.Key] = s.Default
	}
	for _, e := range env {
		k, v, ok := strings.Cut(e, "=")
		name, ours := strings.CutPrefix(k, EnvPrefix)
		if !ok || !ours || k == CACertsVar || k == SystemPackagesVar {
			continue
		}
		name = strings.ToLower(name)
		if !Known(name) {
			return nil, nil, fmt.Errorf("unknown setting %s", k)
		}
		vals[name] = v
	}
	rest := make([]string, 0, len(args))
	for _, a := range args {
		k, v, ok := strings.Cut(a, "=")
		name, ours := strings.CutPrefix(k, ArgPrefix)
		if !ok || !ours {
			rest = append(rest, a)
			continue
		}
		if !Known(name) {
			return nil, nil, fmt.Errorf("unknown boot argument %s", k)
		}
		vals[name] = v
	}
	for _, s := range Settings {
		if err := ValidateValue(s.Key, vals[s.Key]); err != nil {
			return nil, nil, err
		}
		vals[s.Key] = Normalize(s.Key, vals[s.Key])
	}
	return vals, rest, nil
}

var ErrUnknown = errors.New("identity: unknown variable")

func ValidateEnv(env map[string]string) error {
	for _, k := range slices.Sorted(maps.Keys(env)) {
		v := env[k]
		switch {
		case k == CACertsVar:
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("%s is empty", CACertsVar)
			}
		case k == SystemPackagesVar:
			if err := ValidateSystemPackages(v); err != nil {
				return err
			}
		case strings.HasPrefix(k, EnvPrefix):
			if err := ValidateValue(strings.ToLower(strings.TrimPrefix(k, EnvPrefix)), v); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w %s", ErrUnknown, k)
		}
	}
	return nil
}
