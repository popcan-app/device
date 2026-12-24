//go:build it && linux

package it

import (
	"context"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestInputOnAnExtraDisplay(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	const w, h = 720, 1280
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: w, Height: h, DPI: 320})
	if err != nil {
		t.Fatalf("display.create: %v", err)
	}
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
		_ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID})
	})
	touches := map[string]func(wait bool) error{
		"tap": func(wait bool) error {
			_, err := dev.InputTap(ctx, proto.Tap{Display: d.ID, X: 300, Y: 700, Wait: &wait})
			return err
		},
		"swipe": func(wait bool) error {
			_, err := dev.InputSwipe(ctx, proto.Swipe{Display: d.ID, X1: 300, Y1: 700, X2: 420, Y2: 500, Ms: 200, Wait: &wait})
			return err
		},
		"touch": func(wait bool) error {
			_, err := dev.InputTouch(ctx, proto.Touch{Display: d.ID, Wait: &wait, Events: []proto.TouchEvent{
				{Type: "down", Pointers: []proto.Pointer{{X: 300, Y: 700}}},
				{Type: "up", Pointers: []proto.Pointer{{X: 300, Y: 700}}, DelayMs: 60},
			}})
			return err
		},
	}
	for name, send := range touches {
		for _, wait := range []bool{true, false} {
			if err := send(wait); !proto.IsCode(err, proto.CodeRejected) {
				t.Errorf("%s with wait=%v on an empty display: %v, want rejected", name, wait, err)
			}
		}
	}

	since := time.Now().UnixMilli() - 1000
	probe(t, d.ID, url.Values{})
	shown := func(text string) *proto.Node {
		m, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "textbox", Package: probePkg, Display: &d.ID}, TimeoutMs: 15000})
		if err != nil || m.Match == nil {
			t.Fatalf("%s: the probe's text field on display %d: %v", text, d.ID, err)
		}
		return m.Match
	}
	shown("start")
	time.Sleep(time.Second)

	lands := func(t *testing.T) {
		for _, wait := range []bool{true, false} {
			for name, send := range touches {
				sent := time.Now().UnixMilli() - 50
				start := time.Now()
				if err := send(wait); err != nil {
					t.Fatalf("%s with wait=%v: %v", name, wait, err)
				}
				took := time.Since(start)
				landedOn(t, d.ID, "ACTION_DOWN", sent, 300, 700)
				up := [2]int{300, 700}
				if name == "swipe" {
					up = [2]int{420, 500}
				}
				landedOn(t, d.ID, "ACTION_UP", sent, up[0], up[1])
				t.Logf("%s with wait=%v landed, the call took %v", name, wait, took)
				time.Sleep(150 * time.Millisecond)
			}
		}
	}
	types := func(t *testing.T, ctx context.Context, text string) {
		b := shown(text).Bounds
		if _, err := dev.InputTap(ctx, proto.Tap{Display: d.ID, X: float64(b[0]+b[2]) / 2, Y: float64(b[1]+b[3]) / 2}); err != nil {
			t.Fatalf("tap on the text field: %v", err)
		}
		imeState(t, ctx, func(s proto.ImeState) bool { return s.Active && s.Editor != nil && s.Editor.Package == probePkg })
		if err := dev.ImeCommit(ctx, proto.ImeText{Text: text}); err != nil {
			t.Fatalf("ime.commit: %v", err)
		}
		probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE text ") && strings.Contains(s, text) }, 20*time.Second)
	}
	t.Run("no stream", func(t *testing.T) {
		lands(t)
		types(t, ctxFor(t, time.Minute), "alone")
	})
	t.Run("with a stream", func(t *testing.T) {
		st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: d.ID, MaxSize: 720, MaxFps: 30})
		if err != nil {
			t.Fatalf("screen: %v", err)
		}
		defer st.Close()
		go func() { _, _ = io.Copy(io.Discard, st) }()
		time.Sleep(time.Second)
		lands(t)
		types(t, ctxFor(t, time.Minute), "watched")
	})
	t.Run("after the stream", lands)
	s, err := dev.DisplayScreenshot(ctx, proto.Screenshot{ID: d.ID, Format: "jpeg"})
	if err != nil || s.Width != w || s.Height != h || !isJPEG(s.JPEG) {
		t.Fatalf("screenshot %dx%d: %v", s.Width, s.Height, err)
	}

	const outside = w + 200
	no := false
	if q, err := dev.InputTap(ctx, proto.Tap{Display: d.ID, X: outside, Y: 700, Wait: &no}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("a tap where no window is: %+v %v, want rejected", q, err)
	}
	quick := func(what string, send func() (proto.Queued, error)) {
		t.Helper()
		start := time.Now()
		q, err := send()
		if took := time.Since(start); err != nil || !q.Queued || !q.Pending || took > 700*time.Millisecond {
			t.Fatalf("%s: %+v %v after %v, want pending at once", what, q, err, took)
		}
	}
	quick("a touch that starts late", func() (proto.Queued, error) {
		return dev.InputTouch(ctx, proto.Touch{Display: d.ID, Wait: &no, Events: []proto.TouchEvent{
			{Type: "down", Pointers: []proto.Pointer{{X: 300, Y: 700}}, DelayMs: 1500},
			{Type: "up", Pointers: []proto.Pointer{{X: 300, Y: 700}}, DelayMs: 60},
		}})
	})
	if _, err := dev.InputTap(ctx, proto.Tap{Display: d.ID, X: 300, Y: 700}); err != nil {
		t.Fatalf("a tap behind the late touch: %v", err)
	}
	if q, err := dev.InputSwipe(ctx, proto.Swipe{Display: d.ID, X1: 300, Y1: 700, X2: 420, Y2: 500, Ms: 8000, Wait: &no}); err != nil || q.Pending {
		t.Fatalf("a long swipe: %+v %v, want it landed", q, err)
	}
	quick("a tap nothing will take, behind the swipe", func() (proto.Queued, error) {
		return dev.InputTap(ctx, proto.Tap{Display: d.ID, X: outside, Y: 700, Wait: &no})
	})
	dropped := make(chan error, 1)
	go func() {
		_, err := dev.Lane(d.ID).InputTap(ctx, proto.Tap{Display: d.ID, X: 300, Y: 700})
		dropped <- err
	}()
	time.Sleep(500 * time.Millisecond)
	if err := dev.DisplayRemove(ctx, proto.DisplayRef{ID: d.ID}); err != nil {
		t.Fatalf("display.remove: %v", err)
	}
	select {
	case err := <-dropped:
		if !proto.IsCode(err, proto.CodeNotFound) {
			t.Fatalf("a tap dropped with its display: %v, want not_found", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a tap dropped with its display never answers")
	}
}
