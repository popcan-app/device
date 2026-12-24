package proto

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const javaSources = "../apps/device/src/app/popcan/device"

var (
	javaCase     = regexp.MustCompile(`(?m)^\s*case ("[^:]*"):`)
	javaString   = regexp.MustCompile(`"([^"\\]*)"`)
	javaName     = regexp.MustCompile(`"([a-z][A-Za-z0-9]*(?:\.[A-Za-z][A-Za-z0-9]*)+)"`)
	javaFeatures = regexp.MustCompile(`(?s)static void features\(JSONArray f\) \{.*?\n    \}`)
	javaPut      = regexp.MustCompile(`\.put\("([A-Za-z0-9]+)"\)`)
	javaFiles    = []string{"passkeys.json", "passkeys.json.tmp"}
)

func systemApp(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob(javaSources + "/*.java")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources of the system app: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(src)
	}
	return b.String()
}

func same(t *testing.T, what string, java, code []string) {
	t.Helper()
	slices.Sort(java)
	for _, j := range slices.Compact(java) {
		if !slices.Contains(code, j) {
			t.Errorf("%s %q is in the system app but not in the package", what, j)
		}
	}
	for _, c := range code {
		if !slices.Contains(java, c) {
			t.Errorf("%s %q is in the package but not in the system app", what, c)
		}
	}
}

func TestMethodsMatchTheSystemApp(t *testing.T) {
	java := []string{}
	for _, m := range javaCase.FindAllStringSubmatch(systemApp(t), -1) {
		for _, s := range javaString.FindAllStringSubmatch(m[1], -1) {
			if strings.Contains(s[1], ".") || s[1] == "ping" {
				java = append(java, s[1])
			}
		}
	}
	same(t, "method", java, Methods)
}

func TestEventsMatchTheSystemApp(t *testing.T) {
	events := slices.DeleteFunc(Events(), func(e string) bool { return e == EventHello })
	var spaces, java []string
	for _, n := range slices.Concat(Methods, events) {
		if space, _, dotted := strings.Cut(n, "."); dotted {
			spaces = append(spaces, space)
		}
	}
	for _, m := range javaName.FindAllStringSubmatch(javaCase.ReplaceAllString(systemApp(t), ""), -1) {
		space, _, _ := strings.Cut(m[1], ".")
		method := slices.Contains(Methods, m[1]) && !slices.Contains(events, m[1])
		if slices.Contains(spaces, space) && !method && !slices.Contains(javaFiles, m[1]) {
			java = append(java, m[1])
		}
	}
	same(t, "event", java, events)
}

func TestFeaturesMatchTheSystemApp(t *testing.T) {
	src := systemApp(t)
	lines := javaFeatures.FindAllString(src, -1)
	for l := range strings.Lines(src) {
		if strings.Contains(l, `"features"`) {
			lines = append(lines, l)
		}
	}
	var java []string
	for _, l := range lines {
		for _, m := range javaPut.FindAllStringSubmatch(l, -1) {
			java = append(java, m[1])
		}
	}
	same(t, "feature", java, Features)
}
