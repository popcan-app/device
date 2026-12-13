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

func TestTouchAfterSheet(t *testing.T) {
	phase(t, "")
	ds, err := dev.DisplayList(ctxFor(t, 30*time.Second))
	if err != nil {
		t.Fatalf("display.list: %v", err)
	}
	var w, h float64
	for _, d := range ds.Displays {
		if d.ID == 0 {
			w, h = float64(d.Width), float64(d.Height)
		}
	}
	if w == 0 {
		t.Fatal("no display 0")
	}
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
	start := time.Now()
	_, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: 300, Y: 300})
	took := time.Since(start)
	e, ok := errors.AsType[*proto.Error](err)
	if !ok || e.Code != proto.CodeRejected {
		t.Fatalf("a tap under the sheet's dim: %v, want rejected", err)
	}
	if took < 900*time.Millisecond || took > 5*time.Second {
		t.Fatalf("rejected after %v, want about a second", took)
	}
	if e.Obscured == nil || e.Obscured.UID != 1000 || !strings.HasPrefix(e.Obscured.Window, "Dim Layer for ") {
		t.Fatalf("obscured = %+v, want the system's dim layer", e.Obscured)
	}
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
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"overlay": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE overlay "+id+" shown" }, 30*time.Second)
	web := serveWeb(t)
	if _, err := dev.BrowserOpen(ctxFor(t, time.Minute), proto.BrowserOpen{Display: 0, URL: web + "/page"}); err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	waitPage(t, 0, "/page")
	time.Sleep(time.Second)
	start := time.Now()
	_, err := dev.InputTap(ctxFor(t, 30*time.Second), proto.Tap{X: 300, Y: 600})
	took := time.Since(start)
	e, ok := errors.AsType[*proto.Error](err)
	if !ok || e.Code != proto.CodeRejected {
		t.Fatalf("a tap under another app's overlay: %v, want rejected", err)
	}
	if took > 500*time.Millisecond {
		t.Fatalf("rejected after %v: the device waited out another app's overlay", took)
	}
	if e.Obscured == nil || e.Obscured.Package != probePkg || e.Obscured.UID < 10000 {
		t.Fatalf("obscured = %+v, want the probe's overlay", e.Obscured)
	}
	t.Logf("rejected after %v, obscured by %q of %s", took, e.Obscured.Window, e.Obscured.Package)
}
