//go:build it && linux

package it

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

// serveCookies titles every page with the cookie it was asked with and sets one below /set/.
func serveCookies(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v, ok := strings.CutPrefix(r.URL.Path, "/set/"); ok {
			http.SetCookie(w, &http.Cookie{Name: "who", Value: v, Path: "/", MaxAge: 86400})
		}
		who := "nobody"
		if c, err := r.Cookie("who"); err == nil {
			who = c.Value
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>who=%s</title><p>%s</p>`, who, r.URL.Path)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://127.0.0.1:" + webPort
}

func TestBrowserSessions(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 6*time.Minute)
	web := serveCookies(t)
	if _, err := dev.AppsStop(owner, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	d, err := dev.DisplayCreate(owner, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 320})
	if err != nil {
		t.Fatalf("display.create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = dev.BrowserSessionsRemove(ctxFor(t, time.Minute), proto.BrowserSessionsRemove{Names: []string{"it-a", "it-b"}})
		_ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID})
	})
	n := 0
	see := func(display int, session, path, want string) proto.WebPage {
		t.Helper()
		n++
		path = fmt.Sprintf("%s?n=%d", path, n)
		w, err := dev.BrowserOpen(owner, proto.BrowserOpen{Display: display, URL: web + path, Session: session})
		if err != nil || w.Session != session {
			t.Fatalf("browser.open %s in %q: %+v %v", path, session, w, err)
		}
		pg := waitPage(t, display, path)
		if pg.Title != "who="+want || pg.Session != session {
			t.Fatalf("%s on display %d in %q: %+v, want who=%s", path, display, session, pg, want)
		}
		return pg
	}
	sessions := func() map[string]proto.BrowserSession {
		t.Helper()
		l, err := dev.BrowserSessionsList(owner)
		if err != nil || len(l) == 0 || l[0].Name != "" {
			t.Fatalf("browser.sessions.list: %+v %v", l, err)
		}
		out := map[string]proto.BrowserSession{}
		for _, s := range l {
			out[s.Name] = s
		}
		return out
	}

	see(0, "", "/set/shared", "nobody")
	first := see(0, "", "/first", "shared")
	second := see(d.ID, "", "/second", "shared")
	for _, pg := range []proto.WebPage{first, second} {
		md, err := dev.WebMarkdown(owner, proto.WebSnapshotRequest{Page: pg.Page})
		if err != nil || md.URL != pg.URL {
			t.Fatalf("two windows of one session: %+v %v, want %s", md, err, pg.URL)
		}
	}

	see(d.ID, "it-a", "/set/a", "nobody")
	see(d.ID, "it-a", "/a", "a")
	see(d.ID, "", "/shared", "shared")
	see(d.ID, "it-a", "/a", "a")
	see(0, "it-b", "/b", "nobody")
	all := sessions()
	a := all["it-a"]
	if !slices.Contains(a.Sites, "127.0.0.1") || len(a.Pages) == 0 || a.Bytes == 0 || len(all["it-b"].Sites) != 0 || !slices.Contains(all[""].Sites, "127.0.0.1") {
		t.Fatalf("sessions: %+v", all)
	}

	agent := proto.AsAgent(owner)
	if _, err := dev.BrowserSessionsList(agent); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("browser.sessions.list of an agent: %v", err)
	}
	if _, err := dev.BrowserSessionsRemove(agent, proto.BrowserSessionsRemove{Names: []string{"it-a"}}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("browser.sessions.remove of an agent: %v", err)
	}
	if _, err := dev.BrowserSessionsRemove(owner, proto.BrowserSessionsRemove{Names: []string{""}}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Errorf("removing the shared session: %v", err)
	}
	if _, err := dev.BrowserOpen(owner, proto.BrowserOpen{URL: web + "/x", Session: "display_3"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Errorf("a session named as a display: %v", err)
	}

	if _, err := dev.BrowserSessionsClear(owner, proto.BrowserSessionClear{Name: "display_0"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Errorf("clearing the shared session by its inner name: %v", err)
	}
	if r, err := dev.BrowserSessionsClear(owner, proto.BrowserSessionClear{Name: "it-a", Site: "127.0.0.1"}); err != nil || r.Cookies != 1 {
		t.Fatalf("clearing a site: %+v %v", r, err)
	}
	see(d.ID, "it-a", "/set/again", "nobody")
	see(0, "", "/still", "shared")

	gone, err := dev.BrowserSessionsRemove(owner, proto.BrowserSessionsRemove{Names: []string{"it-a"}})
	if err != nil || !slices.Equal(gone, []string{"it-a"}) {
		t.Fatalf("browser.sessions.remove: %v %v", gone, err)
	}
	if _, ok := sessions()["it-a"]; ok {
		t.Fatal("a removed session is still listed")
	}
	p, err := dev.WebPages(owner, proto.WebPagesRequest{})
	if err != nil || slices.ContainsFunc(p.Pages, func(pg proto.WebPage) bool { return pg.Session == "it-a" }) {
		t.Fatalf("pages of a removed session: %+v %v", p.Pages, err)
	}
	see(d.ID, "it-a", "/a", "nobody")

	if _, err := dev.AppsStop(owner, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	before, err := dev.DisplayList(owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dev.BrowserSessionsClear(owner, proto.BrowserSessionClear{}); err != nil {
		t.Fatalf("clearing the shared session with the browser stopped: %v", err)
	}
	after, err := dev.DisplayList(owner)
	if err != nil || len(after.Displays) != len(before.Displays) {
		t.Fatalf("displays %+v, before %+v: %v", after.Displays, before.Displays, err)
	}
	if l, err := dev.BrowserList(owner); err != nil || len(l.Windows) != 0 {
		t.Fatalf("a window the owner did not open: %+v %v", l, err)
	}
	see(0, "", "/cleared", "nobody")

	if _, err := dev.AppsStop(owner, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	see(d.ID, "it-b", "/set/b", "nobody")
	if l, err := dev.BrowserList(owner); err != nil || len(l.Windows) != 1 {
		t.Fatalf("windows %+v %v", l, err)
	}
	if r, err := dev.WebCookies(owner, proto.WebCookiesRequest{WebSite: proto.WebSite{Site: web}}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("cookies of a site with only another session open: %+v %v", r, err)
	}
}

func TestWebFetch(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	req := proto.WebFetchRequest{URL: "https://127.0.0.1/", AllowHosts: []string{"127.0.0.1"}}
	if !dev.Hello().Has(proto.FeatureWebFetch) {
		if _, err := dev.WebFetch(ctx, req); !proto.IsCode(err, proto.CodeUnsupported) {
			t.Fatalf("web.fetch without the feature: %v", err)
		}
		t.Skip("this browser sends no requests without a page")
	}
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	for _, c := range []struct {
		change func(*proto.WebFetchRequest)
		want   string
	}{
		{func(*proto.WebFetchRequest) {}, proto.CodeHostRefused},
		{func(r *proto.WebFetchRequest) { r.URL = "http://example.com/" }, proto.CodeBadRequest},
		{func(r *proto.WebFetchRequest) { r.URL = "https://example.com/" }, proto.CodeHostRefused},
		{func(r *proto.WebFetchRequest) { r.Headers = map[string]string{"Cookie": "a=b"} }, proto.CodeBadRequest},
		{func(r *proto.WebFetchRequest) {
			r.URL, r.AllowHosts, r.Session = "https://example.com/", []string{"example.com"}, "it-nobody"
		}, proto.CodeNoSlot},
		{func(r *proto.WebFetchRequest) { r.AllowHosts = nil }, proto.CodeBadRequest},
	} {
		r := req
		c.change(&r)
		if _, err := dev.WebFetch(ctx, r); !proto.IsCode(err, c.want) {
			t.Errorf("%+v: %v, want %s", r, err, c.want)
		}
	}
	if l, err := dev.BrowserList(ctx); err != nil || len(l.Windows) != 0 {
		t.Errorf("a window the owner did not open: %+v %v", l, err)
	}
}
