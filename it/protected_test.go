//go:build it && linux

package it

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/png"
	"io"
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestProtectedWindows(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if !dev.Hello().Has(proto.FeatureProtectedWindows) {
		t.Fatal("no feature protectedWindows")
	}
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
		_ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID})
	})
	for _, display := range []int{0, d.ID} {
		if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
			t.Fatal(err)
		}
		show := func(secure string) {
			probe(t, display, url.Values{"secure": {secure}})
			if m, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Role: "textbox", Package: probePkg, Display: &display}, TimeoutMs: 15000}); err != nil || m.Match == nil {
				t.Fatalf("the probe on display %d: %v", display, err)
			}
			time.Sleep(2 * time.Second)
		}
		show("off")
		open := firstKeyframe(t, display)
		show("on")
		for who, ctx := range map[string]func() (proto.ScreenshotResult, error){
			"owner": func() (proto.ScreenshotResult, error) {
				return dev.DisplayScreenshot(ctx, proto.Screenshot{ID: display})
			},
			"agent": func() (proto.ScreenshotResult, error) {
				return dev.DisplayScreenshot(proto.AsAgent(ctx), proto.Screenshot{ID: display})
			},
		} {
			s, err := ctx()
			if err != nil {
				t.Fatalf("screenshot of display %d for the %s: %v", display, who, err)
			}
			if allBlack(t, s.PNG) {
				t.Errorf("the protected window on display %d is black for the %s", display, who)
			}
		}
		c, err := dev.UiCapture(ctx, proto.UICapture{Selector: proto.Selector{Role: "textbox", Package: probePkg, Display: &display}})
		if err != nil {
			t.Fatalf("ui.capture on display %d: %v", display, err)
		}
		if allBlack(t, c.PNG) {
			t.Errorf("an element of the protected window on display %d is black", display)
		}
		if got := firstKeyframe(t, display); got < open/2 {
			t.Errorf("the first picture of display %d has %d bytes with the window protected and %d without", display, got, open)
		}
	}
}

func allBlack(t *testing.T, png []byte) bool {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	b := m.Bounds()
	lit, all := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			all++
			if r, g, bl, _ := m.At(x, y).RGBA(); r+g+bl > 3*0x1000 {
				lit++
			}
		}
	}
	return lit < all/4
}

func firstKeyframe(t *testing.T, display int) int {
	t.Helper()
	st, err := dev.OpenScreen(ctxFor(t, time.Minute), proto.ScreenRequest{Display: display, MaxSize: 1280, MaxFps: 30, Framing: "length"})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	defer time.AfterFunc(45*time.Second, func() { _ = st.Close() }).Stop()
	for {
		var n [4]byte
		if _, err := io.ReadFull(st, n[:]); err != nil {
			t.Fatalf("no keyframe of display %d: %v", display, err)
		}
		frame := make([]byte, binary.BigEndian.Uint32(n[:]))
		if _, err := io.ReadFull(st, frame); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(nalTypes(frame), []byte{5}) {
			return len(frame)
		}
	}
}
