package proto

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	docName    = regexp.MustCompile("`([a-z][A-Za-z0-9]*(?:\\.[A-Za-z0-9]+)*)`")
	docSocket  = regexp.MustCompile("`@(popcan\\.[a-z.]+)`")
	docSection = regexp.MustCompile(`^## `)
)

func protocolDoc(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../docs/PROTOCOL.md")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(b), "\n")
}

func tableNames(lines []string, section string) []string {
	var out []string
	in := false
	for _, l := range lines {
		if docSection.MatchString(l) {
			in = l == "## "+section
			continue
		}
		if !in || !strings.HasPrefix(l, "| `") {
			continue
		}
		cell, _, _ := strings.Cut(strings.TrimPrefix(l, "|"), "|")
		for _, m := range docName.FindAllStringSubmatch(cell, -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func goName(method string) string {
	var b strings.Builder
	for _, part := range strings.Split(method, ".") {
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

func diff(t *testing.T, what string, doc, code []string) {
	t.Helper()
	for _, d := range doc {
		if !slices.Contains(code, d) {
			t.Errorf("%s %q is in docs/PROTOCOL.md but not in the package", what, d)
		}
	}
	for _, c := range code {
		if !slices.Contains(doc, c) {
			t.Errorf("%s %q is in the package but not in docs/PROTOCOL.md", what, c)
		}
	}
}

func TestMethodsMatchProtocolDoc(t *testing.T) {
	lines := protocolDoc(t)
	doc := append(tableNames(lines, "Methods"), tableNames(lines, "Web content")...)
	slices.Sort(doc)
	code := slices.Clone(Methods)
	slices.Sort(code)
	if len(slices.Compact(slices.Clone(code))) != len(code) {
		t.Error("Methods lists a method twice")
	}
	diff(t, "method", slices.Compact(doc), code)
	api := reflect.TypeFor[API]()
	for _, m := range Methods {
		if _, ok := api.MethodByName(goName(m)); !ok {
			t.Errorf("API has no method %s for %q", goName(m), m)
		}
	}
}

func TestEventsMatchProtocolDoc(t *testing.T) {
	doc := tableNames(protocolDoc(t), "Events")
	code := slices.DeleteFunc(Events(), func(e string) bool { return e == EventHello })
	diff(t, "event", doc, code)
}

func TestFeaturesMatchProtocolDoc(t *testing.T) {
	for _, l := range protocolDoc(t) {
		i := strings.Index(l, `"features":[`)
		if i < 0 {
			continue
		}
		rest := l[i+len(`"features":`):]
		var doc []string
		if err := json.Unmarshal([]byte(rest[:strings.Index(rest, "]")+1]), &doc); err != nil {
			t.Fatal(err)
		}
		diff(t, "feature", doc, Features)
		return
	}
	t.Fatal("no hello example with features in docs/PROTOCOL.md")
}

func TestSocketsMatchProtocolDoc(t *testing.T) {
	var headed []string
	all := map[string]bool{}
	for _, l := range protocolDoc(t) {
		for _, m := range docSocket.FindAllStringSubmatch(l, -1) {
			all[m[1]] = true
			if strings.HasPrefix(l, "### ") {
				headed = append(headed, m[1])
			}
		}
	}
	for _, s := range Sockets {
		if !all[s] {
			t.Errorf("socket %q is not in docs/PROTOCOL.md", s)
		}
	}
	for _, s := range append(headed, SocketDevice) {
		if !slices.Contains(Sockets, s) {
			t.Errorf("socket %q has a section in docs/PROTOCOL.md but no constant", s)
		}
	}
	if len(headed) < len(Sockets)-1 {
		t.Errorf("only %d socket sections for %d side sockets", len(headed), len(Sockets)-1)
	}
}
