//go:build it && linux

package it

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestAnAnswerSaysThatThePageStillMoves(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 6*time.Minute)
	web, opened := serveLinks(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: d.ID, URL: web + "/moving"}); err != nil {
		t.Fatal(err)
	}
	waitPage(t, d.ID, "/moving")
	link := proto.Selector{Role: "link", Display: &d.ID}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: link, TimeoutMs: 30000}); err != nil {
		t.Fatal(err)
	}
	tree := func(display int) (proto.Tree, []proto.Node) {
		t.Helper()
		start := time.Now()
		r, err := dev.UiTree(ctx, proto.UITree{Display: &display})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("display %d: moving %v after %v", display, r.Moving, time.Since(start))
		var nodes []proto.Node
		for _, w := range r.Windows {
			nodes = append(nodes, w.Nodes...)
		}
		return r, nodes
	}

	scrolled := make(chan error, 1)
	go func() {
		_, err := dev.InputSwipe(ctx, proto.Swipe{Display: d.ID, X1: 500, Y1: 1700, X2: 500, Y2: 200, Ms: 9000})
		scrolled <- err
	}()
	time.Sleep(time.Second)
	if r, _ := tree(d.ID); !r.Moving {
		t.Error("ui.tree under a moving finger doesn't say that the page moves")
	}
	if r, err := dev.UiFind(ctx, proto.UIFind{Selector: link, Limit: 1}); err != nil || !r.Moving {
		t.Errorf("ui.find under a moving finger: moving %v, %v", r.Moving, err)
	}
	if r, err := dev.UiWait(ctx, proto.UIWait{Selector: link}); err != nil || !r.Moving {
		t.Errorf("ui.wait under a moving finger: moving %v, %v", r.Moving, err)
	}
	if r, _ := tree(0); r.Moving {
		t.Error("a display that stands still is said to move")
	}
	if err := <-scrolled; err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if r, _ := tree(d.ID); r.Moving {
		t.Error("a page at rest is said to move")
	}

	for i := range 8 {
		t.Run(fmt.Sprintf("fling %d", i), func(t *testing.T) {
			if i%4 == 3 {
				time.Sleep(16 * time.Second)
			}
			for range 1 + i%3 {
				if _, err := dev.InputSwipe(ctx, proto.Swipe{Display: d.ID, X1: 500, Y1: 1500, X2: 500, Y2: 650, Ms: 80}); err != nil {
					t.Fatal(err)
				}
			}
			r, nodes := tree(d.ID)
			for until := time.Now().Add(20 * time.Second); r.Moving; r, nodes = tree(d.ID) {
				if time.Now().After(until) {
					t.Fatal("the page never came to rest")
				}
			}
			tapMiddleLink(ctx, t, d.ID, nodes, opened)
		})
	}
}

func TestAnElementScrolledOutIsNotPressed(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"row": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE row "+id+" shown" }, 30*time.Second)
	time.Sleep(time.Second)
	display := 0
	r, err := dev.UiTree(ctx, proto.UITree{Display: &display})
	if err != nil {
		t.Fatal(err)
	}
	var item *proto.Node
	for _, w := range r.Windows {
		findNode(w.Nodes, func(n proto.Node) bool {
			if b := n.Bounds; b[0] > b[2] || b[1] > b[3] {
				t.Errorf("%s %q has the bounds %v", n.Class, n.Name, b)
			}
			return false
		})
		if n := findNode(w.Nodes, func(n proto.Node) bool { return n.Name == "Item 3" }); n != nil {
			item = n
		}
	}
	if item == nil {
		t.Fatal("the tree leaves out the item that is scrolled out")
	}
	t.Logf("bounds %v", item.Bounds)
	sent := time.Now().UnixMilli() - 50
	for _, by := range []proto.UIAct{
		{Ref: item.Ref, Action: "tap"}, {NodeID: item.NodeID, Action: "tap"},
		{Ref: item.Ref}, {NodeID: item.NodeID, Action: "longClick"},
	} {
		r, err := dev.UiAct(ctx, by)
		if e, ok := errors.AsType[*proto.Error](err); !ok || e.Code != proto.CodeRejected || !strings.Contains(e.Message, "off screen") {
			t.Errorf("ref %q, nodeId %q, action %q: %+v, %v", by.Ref, by.NodeID, by.Action, r, err)
		}
	}
	if _, err := dev.UiCapture(ctx, proto.UICapture{Ref: item.Ref, Pad: 100}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("a picture of it: %v", err)
	}
	time.Sleep(2 * time.Second)
	l, err := dev.LogsRead(ctx, proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: sent, Max: 1000})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		if strings.HasPrefix(e.Message, "PROBE touch ") {
			t.Errorf("something else was pressed: %q", e.Message)
		}
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{Name: "Item 0", Exact: true, Display: &display}, Action: "tap"}); err != nil {
		t.Errorf("an item in view: %v", err)
	}
}
