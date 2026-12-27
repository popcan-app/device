//go:build it && linux

package it

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

var linkName = regexp.MustCompile(`^Link \d+$`)

func serveLinks(t *testing.T) (string, <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	opened := make(chan string, 64)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n, ok := strings.CutPrefix(r.URL.Path, "/link/"); ok {
			opened <- "Link " + n
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta name=viewport content="width=device-width"><title>Popcan it `+r.URL.Path+`</title><style>a{display:block;height:80px}</style>`)
		for i := range 300 {
			fmt.Fprintf(w, `<a href="/link/%d">Link %d</a><p>Text %d</p>`, i, i, i)
		}
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://127.0.0.1:" + webPort, opened
}

func middleLink(nodes []proto.Node, y int) *proto.Node {
	for i := range nodes {
		n := &nodes[i]
		if n.Role == "link" && linkName.MatchString(n.Name) && n.Bounds[1] <= y && y < n.Bounds[3] {
			return n
		}
		if m := middleLink(n.Children, y); m != nil {
			return m
		}
	}
	return nil
}

func TestTreeFollowsAScrollNobodyWatches(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 6*time.Minute)
	web, opened := serveLinks(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	open := func(t *testing.T, display int) {
		if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: display, URL: web + "/links"}); err != nil {
			t.Fatal(err)
		}
		waitPage(t, display, "/links")
		if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "link", Name: "Link 1", Exact: true, Display: &display}, TimeoutMs: 30000}); err != nil {
			t.Fatal(err)
		}
	}
	for _, display := range []int{0, d.ID} {
		t.Run(fmt.Sprintf("display %d", display), func(t *testing.T) {
			open(t, display)
			for range 6 {
				scroll(ctx, t, display)
				r, err := dev.UiTree(ctx, proto.UITree{Display: &display})
				if err != nil {
					t.Fatal(err)
				}
				var nodes []proto.Node
				for _, w := range r.Windows {
					nodes = append(nodes, w.Nodes...)
				}
				tapMiddleLink(ctx, t, display, nodes, opened)
			}
		})
	}
	t.Run("bridge", func(t *testing.T) {
		if err := dev.Hello().Require(proto.FeatureUIBridge); err != nil {
			t.Skip(err)
		}
		open(t, 0)
		sub := dev.Subscribe(1024, "ui.*")
		defer sub.Close()
		off := false
		t.Cleanup(func() { _, _ = dev.UiSubscribe(ctxFor(t, 30*time.Second), proto.UISubscribe{Display: 0, On: &off}) })
		if _, err := dev.UiSubscribe(ctx, proto.UISubscribe{Display: 0}); err != nil {
			t.Fatal(err)
		}
		nodes := map[string]proto.Node{}
		for range 6 {
			scroll(ctx, t, 0)
			follow(sub, nodes)
			tapMiddleLink(ctx, t, 0, slices.Collect(maps.Values(nodes)), opened)
		}
	})
}

func scroll(ctx context.Context, t *testing.T, display int) {
	t.Helper()
	w, h := displaySize(t, display)
	x := float64(int(w) / 2)
	y1 := float64(int(h) * 3 / 4)
	y2 := float64(int(h) * 3 / 10)
	if _, err := dev.InputSwipe(ctx, proto.Swipe{Display: display, X1: x, Y1: y1, X2: x, Y2: y2, Ms: 300}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
}

func follow(sub *proto.Subscription, nodes map[string]proto.Node) {
	for {
		select {
		case e := <-sub.C:
			if s, err := proto.DecodeEvent[proto.UISnapshot](e); e.Name == proto.EventUISnapshot && err == nil {
				clear(nodes)
				for _, n := range s.Nodes {
					nodes[n.NodeID] = n
				}
			}
			if d, err := proto.DecodeEvent[proto.UIDelta](e); e.Name == proto.EventUIDelta && err == nil {
				for _, id := range d.Removed {
					delete(nodes, id)
				}
				for _, n := range append(d.Added, d.Changed...) {
					nodes[n.NodeID] = n
				}
			}
		default:
			return
		}
	}
}

func tapMiddleLink(ctx context.Context, t *testing.T, display int, nodes []proto.Node, opened <-chan string) {
	t.Helper()
	w, h := displaySize(t, display)
	startY := int(h) * 3 / 10
	endY := int(h) * 7 / 10
	step := max(20, int(h)/40)
	var n *proto.Node
	for at := startY; n == nil && at < endY; at += step {
		n = middleLink(nodes, at)
	}
	if n == nil {
		t.Error("the tree has no link in the middle of the screen")
		return
	}
	y := (n.Bounds[1] + n.Bounds[3]) / 2
	if _, err := dev.InputTap(ctx, proto.Tap{Display: display, X: float64(int(w) / 2), Y: float64(y)}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-opened:
		t.Logf("%s at %d", got, y)
		if got != n.Name {
			t.Errorf("a tap where the tree has %s opened %s", n.Name, got)
		}
	case <-time.After(5 * time.Second):
		t.Errorf("a tap where the tree has %s opened nothing", n.Name)
	}
}
