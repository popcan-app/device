//go:build it && linux

package it

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestTouchAfterSheet(t *testing.T) {
	phase(t, "")
	w, h := displaySize(t, 0)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	gestures := []struct {
		name string
		send func() error
		y    int
	}{
		{"tap", func() error {
			_, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: w / 2, Y: h / 3})
			return err
		}, int(h / 3)},
		{"swipe", func() error {
			_, err := dev.InputSwipe(ctxFor(t, 30*time.Second), proto.Swipe{X1: w / 2, Y1: h / 2, X2: w / 2, Y2: h / 4, Ms: 200})
			return err
		}, int(h / 2)},
	}
	for _, g := range gestures {
		for round := range 3 {
			since := time.Now().UnixMilli() - 1000
			id := probe(t, 0, url.Values{"sheet": {""}})
			probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" shown" }, 30*time.Second)
			time.Sleep(time.Second)
			if _, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: w / 2, Y: h * 0.85}); err != nil {
				t.Fatalf("%s %d: closing the sheet: %v", g.name, round, err)
			}
			time.Sleep(80 * time.Millisecond)
			sent := time.Now().UnixMilli() - 50
			start := time.Now()
			err := g.send()
			took := time.Since(start)
			if err != nil {
				var o string
				if e, ok := errors.AsType[*proto.Error](err); ok && e.Obscured != nil {
					o = fmt.Sprintf(" (obscured by %q of uid %d)", e.Obscured.Window, e.Obscured.UID)
				}
				t.Fatalf("%s %d right after the sheet closed: %v%s after %v", g.name, round, err, o, took)
			}
			probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" closed" }, 10*time.Second)
			down := probeLog(t, sent, func(s string) bool { return strings.HasPrefix(s, "PROBE touch ACTION_DOWN display=0 ") }, 10*time.Second)
			var x, y int
			if _, err := fmt.Sscanf(down[strings.Index(down, " x="):], " x=%d y=%d", &x, &y); err != nil || y < g.y-80 || y > g.y+80 {
				t.Fatalf("%s %d: the app got %q, want its down at y=%d", g.name, round, down, g.y)
			}
			t.Logf("%s %d delivered after %v", g.name, round, took)
		}
	}
}

func TestTouchUnderCover(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"sheet": {""}})
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" shown" }, 30*time.Second)
	time.Sleep(time.Second)
	sent := time.Now().UnixMilli() - 50
	if _, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: 300, Y: 300}); err != nil {
		t.Fatalf("a tap under the sheet's dim: %v", err)
	}
	landed(t, sent, 300, 300)
}

func TestTouchUnderAppOverlay(t *testing.T) {
	phase(t, "")
	yes, no := true, false
	if _, err := dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Overlay: &yes}); err != nil {
		t.Fatalf("overlay access: %v", err)
	}
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
		_, _ = dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Overlay: &no})
	})
	web := serveWeb(t)
	if _, err := dev.BrowserOpen(ctxFor(t, time.Minute), proto.BrowserOpen{Display: 0, URL: web + "/page"}); err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	waitPage(t, 0, "/page")
	if p, err := dev.UiWait(ctxFor(t, 30*time.Second), proto.UIWait{Selector: proto.Selector{Text: "No thanks", Package: "org.chromium.chrome"}, TimeoutMs: 3000}); err == nil && p.Match != nil {
		b := p.Match.Bounds
		if _, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: float64(b[0]+b[2]) / 2, Y: float64(b[1]+b[3]) / 2}); err != nil {
			t.Fatalf("dismissing Chromium's notifications prompt: %v", err)
		}
	}
	m, err := dev.UiWait(ctxFor(t, 30*time.Second), proto.UIWait{Selector: proto.Selector{Text: "Elsewhere"}, TimeoutMs: 20000})
	if err != nil || m.Match == nil {
		t.Fatalf("ui.wait Elsewhere: %v", err)
	}
	b := m.Match.Bounds
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"overlay": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE overlay "+id+" shown" }, 30*time.Second)
	if _, err := dev.BrowserOpen(ctxFor(t, time.Minute), proto.BrowserOpen{Display: 0, URL: web + "/page"}); err != nil {
		t.Fatalf("browser.open again: %v", err)
	}
	waitPage(t, 0, "/page")
	time.Sleep(time.Second)
	if _, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: float64(b[0]+b[2]) / 2, Y: float64(b[1]+b[3]) / 2}); err != nil {
		t.Fatalf("a tap under another app's overlay: %v", err)
	}
	waitPage(t, 0, "/elsewhere")
}

func TestQueuedTouchWhileStreaming(t *testing.T) {
	phase(t, "")
	w, h := displaySize(t, 0)
	ctx := ctxFor(t, 5*time.Minute)
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 1280, MaxFps: 30, BitRate: 4_000_000})
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	go func() { _, _ = io.Copy(io.Discard, st) }()
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	queued := proto.Tap{X: w / 2, Y: h / 3, Wait: new(false)}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "textbox", Name: "Message", Package: probePkg}, TimeoutMs: 15000}); err != nil {
		t.Fatalf("ui.wait: %v", err)
	}
	time.Sleep(time.Second)
	sent := time.Now().UnixMilli() - 50
	if _, err := dev.InputTap(ctx, queued); err != nil {
		t.Fatalf("queued tap: %v", err)
	}
	landed(t, sent, int(queued.X), int(queued.Y))
	for round := range 3 {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"sheet": {""}})
		probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" shown" }, 30*time.Second)
		time.Sleep(time.Second)
		sent := time.Now().UnixMilli() - 50
		if _, err := dev.InputTap(ctx, queued); err != nil {
			t.Fatalf("round %d: queued tap under the sheet's dim: %v", round, err)
		}
		landed(t, sent, int(queued.X), int(queued.Y))
		if _, err := dev.InputTap(ctx, proto.Tap{X: w / 2, Y: h * 0.85, Wait: new(false)}); err != nil {
			t.Fatalf("round %d: closing the sheet: %v", round, err)
		}
		probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" closed" }, 10*time.Second)
		time.Sleep(80 * time.Millisecond)
		sent = time.Now().UnixMilli() - 50
		if _, err := dev.InputTap(ctx, queued); err != nil {
			t.Fatalf("round %d: queued tap right after the sheet closed: %v", round, err)
		}
		landed(t, sent, int(queued.X), int(queued.Y))
	}
}

func TestStreamMirrorHidden(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	before, err := dev.DisplayList(ctx)
	if err != nil {
		t.Fatalf("display.list: %v", err)
	}
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 1280, MaxFps: 30, BitRate: 4_000_000})
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	go func() { _, _ = io.Copy(io.Discard, st) }()
	time.Sleep(time.Second)
	after, err := dev.DisplayList(ctx)
	if err != nil {
		t.Fatalf("display.list: %v", err)
	}
	listed, top := map[int]bool{}, 0
	for _, d := range after.Displays {
		if d.Name == "popcan-screen" {
			t.Fatalf("display.list shows the stream's mirror: %+v", d)
		}
		listed[d.ID] = true
		top = max(top, d.ID)
	}
	if len(after.Displays) != len(before.Displays) {
		t.Fatalf("display.list changed with a stream open: %+v, then %+v", before.Displays, after.Displays)
	}
	for id := top + 1; id <= top+3; id++ {
		_, err := dev.InputTap(ctx, proto.Tap{Display: id, X: 10, Y: 10, Wait: new(false)})
		if e, ok := errors.AsType[*proto.Error](err); !ok || e.Code != "not_found" {
			t.Fatalf("a queued tap on display %d, which display.list doesn't show: %v", id, err)
		}
	}
	w, h := displaySize(t, 0)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "textbox", Name: "Message", Package: probePkg}, TimeoutMs: 15000}); err != nil {
		t.Fatalf("ui.wait: %v", err)
	}
	time.Sleep(time.Second)
	sent := time.Now().UnixMilli() - 50
	if _, err := dev.InputTap(ctx, proto.Tap{X: w / 2, Y: h / 3, Wait: new(false)}); err != nil {
		t.Fatalf("queued tap on display 0: %v", err)
	}
	landed(t, sent, int(w/2), int(h/3))
}

func displaySize(t *testing.T, display int) (float64, float64) {
	t.Helper()
	ds, err := dev.DisplayList(ctxFor(t, 30*time.Second))
	if err != nil {
		t.Fatalf("display.list: %v", err)
	}
	for _, d := range ds.Displays {
		if d.ID == display {
			return float64(d.Width), float64(d.Height)
		}
	}
	t.Fatalf("no display %d", display)
	return 0, 0
}

func landed(t *testing.T, since int64, x, y int) {
	t.Helper()
	landedOn(t, 0, "ACTION_DOWN", since, x, y)
}

func landedOn(t *testing.T, display int, action string, since int64, x, y int) {
	t.Helper()
	prefix := fmt.Sprintf("PROBE touch %s display=%d ", action, display)
	down := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, 10*time.Second)
	var gx, gy int
	if _, err := fmt.Sscanf(down[strings.Index(down, " x="):], " x=%d y=%d", &gx, &gy); err != nil || gx < x-80 || gx > x+80 || gy < y-80 || gy > y+80 {
		t.Fatalf("the app got %q, want it at %d,%d", down, x, y)
	}
}

func TestTouchWhileSheetCloses(t *testing.T) {
	phase(t, "")
	w, h := displaySize(t, 0)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	const slide = 250
	var refused []string
	app := 0
	for off := 200; off <= 340; off += 4 {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"sheet": {strconv.Itoa(slide)}})
		probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" shown" }, 30*time.Second)
		time.Sleep(500 * time.Millisecond)
		if _, err := dev.InputKey(ctxFor(t, 30*time.Second), proto.Key{Code: 4}); err != nil {
			t.Fatalf("%d ms: back: %v", off, err)
		}
		time.Sleep(time.Duration(off) * time.Millisecond)
		sent := time.Now().UnixMilli() - 50
		start := time.Now()
		kind := "tap"
		var err error
		if off%8 == 0 {
			_, err = dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: w / 2, Y: h * 0.85})
		} else {
			kind = "swipe"
			_, err = dev.InputSwipe(ctxFor(t, 30*time.Second), proto.Swipe{X1: w / 2, Y1: h * 0.85, X2: w / 2, Y2: h * 0.6, Ms: 150})
		}
		took := time.Since(start)
		if err != nil {
			var o string
			if e, ok := errors.AsType[*proto.Error](err); ok && e.Obscured != nil {
				o = fmt.Sprintf(" (obscured by %q of uid %d)", e.Obscured.Window, e.Obscured.UID)
			}
			refused = append(refused, fmt.Sprintf("%s %d ms after back: %v%s after %v", kind, off, err, o, took))
			continue
		}
		probeLog(t, since, func(s string) bool { return s == "PROBE sheet "+id+" closed" }, 10*time.Second)
		got := probeLog(t, sent, func(s string) bool {
			return s == "PROBE sheet "+id+" touch ACTION_DOWN" || strings.HasPrefix(s, "PROBE touch ACTION_DOWN display=0 ")
		}, 10*time.Second)
		if !strings.HasPrefix(got, "PROBE sheet") {
			app++
		}
		t.Logf("%s %d ms after back: %q after %v", kind, off, got, took)
	}
	if len(refused) > 0 {
		t.Fatalf("touches refused while the sheet closed:\n%s", strings.Join(refused, "\n"))
	}
	if app == 0 {
		t.Fatal("no touch reached the app under the sheet")
	}
}

func TestTapOutsidePopup(t *testing.T) {
	phase(t, "")
	w, h := displaySize(t, 0)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	for round := range 3 {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"popup": {""}})
		probeLog(t, since, func(s string) bool { return s == "PROBE popup "+id+" shown" }, 30*time.Second)
		time.Sleep(500 * time.Millisecond)
		sent := time.Now().UnixMilli() - 50
		_, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: w / 4, Y: h * 0.6})
		probeLog(t, since, func(s string) bool { return s == "PROBE popup "+id+" dismissed" }, 10*time.Second)
		time.Sleep(2 * time.Second)
		r, lerr := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: sent, Max: 1000})
		if lerr != nil {
			t.Fatalf("logs: %v", lerr)
		}
		for _, e := range r.Entries {
			if strings.HasPrefix(e.Message, "PROBE touch ACTION_DOWN display=0 ") {
				t.Fatalf("round %d: the tap that closed the popup also reached the app under it: %q (tap: %v)", round, e.Message, err)
			}
		}
		t.Logf("round %d: popup closed, nothing under it touched (tap: %v)", round, err)
	}
}
