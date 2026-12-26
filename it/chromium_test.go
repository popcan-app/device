//go:build it && linux

package it

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const chromiumPkg = "org.chromium.chrome"

func TestChromiumColdLaunch(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 4*time.Minute)
	web := serveWeb(t)
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	time.Sleep(2 * time.Second)
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 1280, MaxFps: 30, BitRate: 4_000_000})
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	go func() { _, _ = io.Copy(io.Discard, st) }()
	since := time.Now().UnixMilli() - 1000
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.launch: %v", err)
	}
	pg := chromiumPage(t)
	nav, err := dev.WebNavigate(ctx, proto.WebNavigate{Page: pg.Page, URL: web + "/cold"})
	if err != nil || !nav.Loaded {
		t.Fatalf("web.navigate %+v: %v", nav, err)
	}
	waitPage(t, 0, "/cold")
	time.Sleep(10 * time.Second)
	r, err := dev.LogsRead(ctx, proto.LogFilter{Tags: []string{"ActivityManager", "InputDispatcher"}, Since: since, Max: 5000, Buffers: []string{"main", "system"}})
	if err != nil {
		t.Fatalf("logs.read: %v", err)
	}
	for _, e := range r.Entries {
		switch {
		case strings.HasPrefix(e.Message, "ANR in "+chromiumPkg):
			t.Errorf("%s", e.Message)
		case e.Tag == "InputDispatcher" && strings.Contains(e.Message, chromiumPkg):
			t.Logf("%s", e.Message)
		}
	}
}

func TestManyBrowserWindows(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 8*time.Minute)
	web := serveWeb(t)
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: chromiumPkg}) })
	owners, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + "/owner"})
	if err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	waitPage(t, 0, "/owner")
	for i := range 26 {
		path := fmt.Sprintf("/window/%d", i)
		w, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + path, NewWindow: true})
		if err != nil || !w.Created {
			t.Fatalf("window %d: %+v, %v", i, w, err)
		}
		waitPage(t, 0, path)
	}
	l, err := dev.BrowserList(ctx)
	if err != nil {
		t.Fatalf("browser.list: %v", err)
	}
	if len(l.Windows) > 18 || !slices.ContainsFunc(l.Windows, func(w proto.BrowserWindow) bool { return w.TaskID == owners.TaskID }) {
		t.Errorf("windows %+v, the owner's is %d", l.Windows, owners.TaskID)
	}
	if w, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + "/after"}); err != nil || w.Created {
		t.Fatalf("browser.open after many windows: %+v, %v", w, err)
	}
	waitPage(t, 0, "/after")

	before := chromiumTasks(t)
	if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Display: 0, Package: chromiumPkg, Activity: "com.google.android.apps.chrome.Main", NewTask: true}); err != nil {
		t.Fatalf("display.launch: %v", err)
	}
	time.Sleep(5 * time.Second)
	if after := chromiumTasks(t); !slices.ContainsFunc(after, func(id int) bool { return !slices.Contains(before, id) }) {
		t.Errorf("a window of Chromium's own beside those of agents did not stay: %v, before %v", after, before)
	}
}

func chromiumTasks(t *testing.T) (ids []int) {
	t.Helper()
	l, err := dev.TasksList(ctxFor(t, 30*time.Second), proto.TasksList{})
	if err != nil {
		t.Fatalf("tasks.list: %v", err)
	}
	for _, k := range l.Tasks {
		if k.Package == chromiumPkg {
			ids = append(ids, k.TaskID)
		}
	}
	return ids
}

func TestOwnersPagesOutliveChromium(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 10*time.Minute)
	web := serveWeb(t)
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: chromiumPkg}) })
	home := func() {
		t.Helper()
		if _, err := dev.UiGlobal(ctx, proto.UIGlobal{Action: "home"}); err != nil {
			t.Fatalf("home: %v", err)
		}
		time.Sleep(3 * time.Second)
	}
	owners := map[string]int{}
	for i := range 3 {
		w, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: fmt.Sprintf("%s/first/%d", web, i), NewWindow: true})
		if err != nil || !w.Created {
			t.Fatalf("window %d: %+v, %v", i, w, err)
		}
		path := fmt.Sprintf("/kept/%d", i)
		o, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + path})
		if err != nil || o.TaskID != w.TaskID {
			t.Fatalf("the owner's page in window %d: %+v, %v", w.TaskID, o, err)
		}
		waitPage(t, 0, path)
		owners[path] = w.TaskID
	}
	home()
	byHand(t, "kill", chromiumPkg)
	time.Sleep(3 * time.Second)
	for i := range 20 {
		path := fmt.Sprintf("/agent/%d", i)
		if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + path, NewWindow: true}); err != nil {
			t.Fatalf("agent's window %d: %v", i, err)
		}
		waitPage(t, 0, path)
	}
	home()
	for path, task := range owners {
		byHand(t, "show", task)
		waitPage(t, 0, path)
	}
}

func chromiumPage(t *testing.T) proto.WebPage {
	t.Helper()
	ctx := ctxFor(t, 2*pageTimeout)
	for {
		p, err := dev.WebPages(ctx, proto.WebPagesRequest{})
		if err == nil {
			for _, pg := range p.Pages {
				if pg.Kind == "chromium" {
					return pg
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no Chromium page after apps.launch")
		case <-time.After(time.Second):
		}
	}
}
