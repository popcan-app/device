package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseWeb(t *testing.T) {
	tests := []struct {
		args   []string
		method string
		want   string
		err    bool
	}{
		{[]string{"pages"}, "web.pages", `{}`, false},
		{[]string{"pages", "-display", "2"}, "web.pages", `{"display":2}`, false},
		{[]string{"markdown", "chrome_devtools_remote/AB"}, "web.snapshot", `{"format":"markdown","main":true,"page":"chrome_devtools_remote/AB"}`, false},
		{[]string{"text", "-main=false", "-max-bytes", "100", "p/1"}, "web.snapshot", `{"format":"text","main":false,"maxBytes":100,"page":"p/1"}`, false},
		{[]string{"markdown"}, "", "", true},
		{[]string{"pdf", "x"}, "", "", true},
		{nil, "", "", true},
	}
	for _, tt := range tests {
		m, p, err := parseWeb(tt.args)
		if (err != nil) != tt.err {
			t.Fatalf("parseWeb(%v) err = %v", tt.args, err)
		}
		if err != nil {
			continue
		}
		b, _ := json.Marshal(p)
		if m != tt.method || string(b) != tt.want {
			t.Errorf("parseWeb(%v) = %s %s", tt.args, m, b)
		}
	}
}

func TestPrintWeb(t *testing.T) {
	var out bytes.Buffer
	if err := printWeb("web.pages", json.RawMessage(`{"pages":[{"page":"chrome_devtools_remote/1","kind":"chromium","package":"org.chromium.chrome","display":0,"url":"http://a/"},{"page":"webview_devtools_remote_9/X","kind":"webview","url":"http://b/"}]}`), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "0        chromium") || !strings.Contains(out.String(), "-        webview") {
		t.Errorf("pages:\n%s", out.String())
	}
	out.Reset()
	if err := printWeb("web.snapshot", json.RawMessage(`{"content":"# Hi\n"}`), &out); err != nil || out.String() != "# Hi\n" {
		t.Errorf("content = %q, %v", out.String(), err)
	}
}
