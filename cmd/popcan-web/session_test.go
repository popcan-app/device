package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func (f *fakeBrowser) asked(method, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		m, params, _ := strings.Cut(c, " ")
		var p map[string]any
		if m == method && json.Unmarshal([]byte(params), &p) == nil {
			v, _ := p[key].(string)
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestSessionClear(t *testing.T) {
	o, f := newOps(t)
	f.cookies = append(f.cookies, cdpCookie{Name: "deep", Domain: "pay.shop.example", Path: "/"}, cdpCookie{Name: "like", Domain: "notshop.example", Path: "/"})
	r := call(t, o, `{"id":1,"method":"session.clear","params":{"slot":"agent_a","site":"shop.example","hosts":["app.shop.example","evil.example"]}}`)
	if r["cookies"] != 3.0 || r["hosts"] != 3.0 {
		t.Fatalf("cleared %v", r)
	}
	if got := f.asked("Network.deleteCookies", "name"); got != "deep pref sid" {
		t.Fatalf("deleted %s", got)
	}
	want := "http://app.shop.example http://pay.shop.example http://shop.example https://app.shop.example https://pay.shop.example https://shop.example"
	if got := f.asked("Storage.clearDataForOrigin", "origin"); got != want {
		t.Fatalf("cleared %s, want %s", got, want)
	}
	if r := call(t, o, `{"id":1,"method":"session.clear","params":{"slot":"agent_a"}}`); r["error"] != nil || !slices.Contains(f.calls, "Network.clearBrowserCookies {}") {
		t.Fatalf("clearing all: %v", r)
	}
	if r := call(t, o, `{"id":1,"method":"session.clear","params":{"slot":"agent_b"}}`); r["error"] != "not_found" {
		t.Fatalf("a session without a page: %v", r)
	}
	if r := call(t, o, `{"id":1,"method":"session.sites","params":{"slot":"agent_a"}}`); !slices.Contains(r["hosts"].([]any), any("pay.shop.example")) {
		t.Fatalf("sites: %v", r)
	}
	if r := call(t, o, `{"id":1,"method":"session.close","params":{"slot":"agent_b"}}`); r["closed"] != 0.0 {
		t.Fatalf("closing a session without a page: %v", r)
	}
	if r := call(t, o, `{"id":1,"method":"up"}`); r["up"] != true {
		t.Fatalf("up: %v", r)
	}
}

func TestChromiumFindsTheStorageItself(t *testing.T) {
	for _, c := range []struct{ site, answer, want string }{
		{"", `{"ok":true}`, ""},
		{"shop.example", `{"ok":true}`, ""},
		{"", `{"ok":false,"error":"no_slot"}`, "not_found"},
		{"", `{"ok":false,"error":"bad_request"}`, "bad_params"},
		{"", `{"ok":false}`, "unavailable"},
	} {
		o, f := newOps(t)
		var asked map[string]string
		f.clear = func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&asked)
			_, _ = io.WriteString(w, c.answer)
		}
		r := call(t, o, `{"id":1,"method":"session.clear","params":{"slot":"agent_a","site":"`+c.site+`"}}`)
		if got, _ := r["error"].(string); got != c.want {
			t.Errorf("%q answers %v, want %q", c.site, r, c.want)
		}
		if _, given := asked["site"]; asked["slot"] != "agent_a" || asked["site"] != c.site || given != (c.site != "") {
			t.Errorf("asked %v", asked)
		}
		if f.asked("Storage.clearDataForOrigin", "origin") != "" {
			t.Errorf("guessed origins too: %v", f.calls)
		}
	}
}

func TestATabThatNeverAnswersHoldsUpNoList(t *testing.T) {
	o, f := newOps(t)
	f.dead = true
	began := time.Now()
	first := call(t, o, `{"id":1,"method":"targets"}`)["targets"].([]any)[0].(map[string]any)
	if first["slot"] != "agent_a" || time.Since(began) > 2*time.Second {
		t.Fatalf("target %v after %s", first, time.Since(began))
	}
}

func TestChromiumDeletesASession(t *testing.T) {
	const ask = `{"id":1,"method":"session.delete","params":{"slot":"r_1f"}}`
	answers := map[string]string{
		`{"ok":true}`:                        "",
		`{"ok":false,"error":"no_slot"}`:     "",
		`{"ok":false,"error":"in_use"}`:      "in_use",
		`{"ok":false,"error":"bad_request"}`: "bad_params",
		`{"ok":false,"error":"failed"}`:      "unavailable",
		`{"ok":false}`:                       "unavailable",
		`no`:                                 "unavailable",
	}
	for answer, want := range answers {
		var path, body string
		o := fetchOps(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			path, body = r.Method+" "+r.URL.Path, string(b)
			_, _ = io.WriteString(w, answer)
		})
		r := call(t, o, ask)
		if path != "POST /json/popcan/delete" || body != `{"slot":"r_1f"}` {
			t.Fatalf("asked %s %s", path, body)
		}
		if got, _ := r["error"].(string); got != want || want == "" && r["deleted"] != (answer == `{"ok":true}`) {
			t.Errorf("%s arrives as %v, want %q", answer, r, want)
		}
	}
	o := fetchOps(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	if r := call(t, o, ask); r["error"] != "unsupported" {
		t.Errorf("an older browser: %v", r)
	}
	if r := call(t, o, `{"id":1,"method":"session.delete","params":{"slot":"../a"}}`); r["error"] != "bad_params" {
		t.Errorf("a path for a slot: %v", r)
	}
}

func TestASiteIsReadInTheSessionAskedFor(t *testing.T) {
	o, f := newOps(t)
	for _, m := range []string{"cookies", "cookies.clear", "storage"} {
		if r := call(t, o, `{"id":1,"method":"`+m+`","params":{"slot":"agent_a","site":"https://shop.example"}}`); r["error"] != nil {
			t.Fatalf("%s: %v", m, r)
		}
	}
	if slices.ContainsFunc(f.browser, func(m string) bool { return strings.HasPrefix(m, "Storage.") }) {
		t.Fatalf("asked the browser's own profile: %v", f.calls)
	}
}

func TestAPageIsFoundByTheNumberOfItsTab(t *testing.T) {
	o, f := newOps(t)
	f.tabs = true
	for range 2 {
		first := call(t, o, `{"id":1,"method":"targets"}`)["targets"].([]any)[0].(map[string]any)
		if first["page"] != "chrome_devtools_remote/AB12" || first["slot"] != "agent_a" || first["displayId"] != 3.0 {
			t.Fatalf("target %v", first)
		}
	}
	asked := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, "Target.getTargetInfo") {
			asked++
		}
	}
	if asked != 2 {
		t.Fatalf("asked %d times, want once for each browser", asked)
	}
}

func TestASiteIsNeverReadInAnotherSession(t *testing.T) {
	o, f := newOps(t)
	for _, m := range []string{"cookies", "cookies.clear", "storage", "storage.clear"} {
		if r := call(t, o, `{"id":1,"method":"`+m+`","params":{"slot":"display_0","site":"https://shop.example"}}`); r["error"] != "not_found" {
			t.Errorf("%s without a page of the session: %v", m, r)
		}
	}
	if slices.ContainsFunc(f.calls, func(c string) bool { return strings.Contains(c, "Storage") || strings.HasPrefix(c, "Network.") }) {
		t.Fatalf("asked another session: %v", f.calls)
	}
}

func TestWithin(t *testing.T) {
	for host, want := range map[string]bool{
		"shop.example": true, ".shop.example": true, "www.shop.example": true, "shop.example:8443": true, "WWW.shop.example:1": true,
		"myshop.example": false, "shop.example.org": false, "org:shop.example": false,
	} {
		if within(host, "shop.example") != want {
			t.Errorf("within(%q) = %v", host, !want)
		}
	}
}
