//go:build it && linux

package it

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func findNode(nodes []proto.Node, match func(proto.Node) bool) *proto.Node {
	for i := range nodes {
		if match(nodes[i]) {
			return &nodes[i]
		}
		if n := findNode(nodes[i].Children, match); n != nil {
			return n
		}
	}
	return nil
}

func TestAPressByNodeIDInAnAppDoesNotWaitForAnotherDisplay(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureUIBridge); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 3*time.Minute)
	web, _ := serveLinks(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: d.ID, URL: web + "/beside"}); err != nil {
		t.Fatal(err)
	}
	waitPage(t, d.ID, "/beside")
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "link", Name: "Link 1", Exact: true, Display: &d.ID}, TimeoutMs: 30000}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.UiGlobal(ctx, proto.UIGlobal{Action: "home"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	display := 0
	best := time.Hour
	for range 3 {
		r, err := dev.UiTree(ctx, proto.UITree{Display: &display})
		if err != nil {
			t.Fatal(err)
		}
		var view *proto.Node
		for _, w := range r.Windows {
			if view == nil {
				view = findNode(w.Nodes, func(n proto.Node) bool { return n.NodeID != "" && n.Package != "" && n.Package != chromiumPkg })
			}
		}
		if view == nil {
			t.Fatal("the home screen has no views")
		}
		scrolled := make(chan error, 1)
		go func() {
			_, err := dev.InputSwipe(ctx, proto.Swipe{Display: d.ID, X1: 500, Y1: 1700, X2: 500, Y2: 200, Ms: 4000})
			scrolled <- err
		}()
		time.Sleep(2 * time.Second)
		start := time.Now()
		if _, err := dev.UiAct(ctx, proto.UIAct{NodeID: view.NodeID, Action: "showOnScreen"}); err != nil && !proto.IsCode(err, "rejected") {
			t.Fatal(err)
		}
		took := time.Since(start)
		t.Logf("%s of %s: %v", view.Role, view.Package, took)
		best = min(best, took)
		if err := <-scrolled; err != nil {
			t.Fatal(err)
		}
	}
	if best > 250*time.Millisecond {
		t.Errorf("a press by nodeId in an app took %v at best while a page scrolled on another display", best)
	}
}

const jumpEvery = 8 * time.Second

func serveJumping(t *testing.T) (string, <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	opened := make(chan string, 64)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pressed" {
			opened <- r.URL.Path
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta name=viewport content="width=device-width"><title>Popcan it %s</title><div id=gap></div><a href="/pressed" style="display:block;height:60px">Jumper</a>
<script>setInterval(()=>{gap.style.height=(Math.floor(Date.now()/%d)%%2*300)+"px"},100)</script>`, r.URL.Path, jumpEvery.Milliseconds())
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://127.0.0.1:" + webPort, opened
}

func TestAPressFollowsAPageThatMovedWhileNobodyLooked(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureUIBridge); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	web, opened := serveJumping(t)
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{URL: web + "/jumping"}); err != nil {
		t.Fatal(err)
	}
	waitPage(t, 0, "/jumping")
	jumper := proto.Selector{Role: "link", Name: "Jumper", Exact: true}
	id := ""
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: jumper, TimeoutMs: 30000}); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		by := proto.UIAct{Selector: jumper, Action: "tap"}
		if i%2 == 1 {
			by = proto.UIAct{NodeID: id, Action: "tap"}
		}
		now := time.Now()
		time.Sleep(now.Truncate(jumpEvery).Add(jumpEvery + 5*time.Second).Sub(now))
		start := time.Now()
		r, err := dev.UiAct(ctx, by)
		if err != nil {
			t.Fatal(err)
		}
		id = r.NodeID
		select {
		case <-opened:
			t.Logf("press %d took %v", i, time.Since(start))
		case <-time.After(3 * time.Second):
			t.Errorf("press %d missed (by nodeId: %v)", i, by.NodeID != "")
		}
	}
}

func TestAnEmptyWebViewDoesNotHoldUpTheStream(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureUIBridge); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 3*time.Minute)
	probe(t, 0, url.Values{"web": {"about:blank"}})
	time.Sleep(5 * time.Second)
	sub := dev.Subscribe(256, proto.EventUISnapshot)
	defer sub.Close()
	off := false
	t.Cleanup(func() { _, _ = dev.UiSubscribe(ctxFor(t, 30*time.Second), proto.UISubscribe{Display: 0, On: &off}) })
	start := time.Now()
	if _, err := dev.UiSubscribe(ctx, proto.UISubscribe{Display: 0}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
		t.Fatal("no snapshot")
	case e := <-sub.C:
		took := time.Since(start)
		s, err := proto.DecodeEvent[proto.UISnapshot](e)
		if err != nil {
			t.Fatal(err)
		}
		empty := findNode(s.Nodes, func(n proto.Node) bool { return n.Class == "android.webkit.WebView" && len(n.ChildIDs) == 0 })
		if empty == nil {
			t.Fatalf("no empty web view among %d nodes", len(s.Nodes))
		}
		t.Logf("%v", took)
		if took > 1200*time.Millisecond {
			t.Errorf("the first snapshot took %v", took)
		}
	}
}
