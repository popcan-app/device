package prototest

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestBrowserSessions(t *testing.T) {
	t.Parallel()
	st := Default()
	st.Sessions = []proto.BrowserSession{{Name: "work", Sites: []string{"a.example", "b.example"}, Pages: []proto.BrowserSessionPage{}}}
	st.Fetched = map[string]proto.WebFetched{"https://a.example/": {Status: 200, Body: []byte("hi")}}
	s := New(st)
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	api, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()

	if l, err := api.BrowserSessionsList(ctx); err != nil || len(l) != 2 || l[0].Name != "" || l[1].Name != "work" {
		t.Fatalf("list: %+v %v", l, err)
	}
	if r, err := api.BrowserSessionsClear(ctx, proto.BrowserSessionClear{Name: "work", Site: "a.example"}); err != nil || r.Cookies != 1 {
		t.Fatalf("clear: %+v %v", r, err)
	}
	req := proto.WebFetchRequest{URL: "https://a.example/", Session: "work", AllowHosts: []string{"a.example"}}
	if r, err := api.WebFetch(ctx, req); err != nil || string(r.Body) != "hi" {
		t.Fatalf("fetch: %+v %v", r, err)
	}
	if gone, err := api.BrowserSessionsRemove(ctx, proto.BrowserSessionsRemove{Names: []string{"work"}}); err != nil || len(gone) != 1 {
		t.Fatalf("remove: %v %v", gone, err)
	}
	if _, err := api.WebFetch(ctx, req); proto.Code(err) != proto.CodeNoSlot {
		t.Fatalf("fetch in a removed session: %v", err)
	}
	if _, err := api.BrowserSessionsRemove(ctx, proto.BrowserSessionsRemove{Names: []string{""}}); proto.Code(err) != proto.CodeBadParams {
		t.Fatalf("removing the shared one: %v", err)
	}
}
