//go:build it && linux

package it

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func near(got, want, by int) bool { return got >= want-by && got <= want+by }

func TestCameraFeed(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	blue := color.RGBA{R: 40, G: 60, B: 220, A: 255}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	draw.Draw(img, img.Bounds(), image.NewUniform(blue), image.Point{}, draw.Src)
	var frame bytes.Buffer
	if err := jpeg.Encode(&frame, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	feed, err := dev.OpenCameraFeed(ctx, proto.CameraFeed{Camera: "back", Format: "jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			if err := feed.WriteFrame(frame.Bytes()); err != nil {
				done <- err
				return
			}
			select {
			case <-stop:
				done <- nil
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		if err := <-done; err != nil {
			t.Errorf("the feed ended: %v", err)
		}
		_ = feed.Close()
	})

	for _, preview := range []string{"surface", "texture"} {
		since := time.Now().Add(-time.Second).UnixMilli()
		probe(t, 0, url.Values{"camera": {"back"}, "preview": {preview}, "seconds": {"12"}})
		line := probeLog(t, since, func(s string) bool { return strings.Contains(s, "camera frame 31 ") }, 40*time.Second)
		var n, w, h, y, u, v int
		if _, err := fmt.Sscanf(line[strings.Index(line, "camera frame"):], "camera frame %d %dx%d Y=%d U=%d V=%d", &n, &w, &h, &y, &u, &v); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if !near(y, 78, 4) || !near(u, 201, 4) || !near(v, 108, 4) {
			t.Errorf("%s: an app reads %s", preview, line)
		}
		shot, err := dev.DisplayScreenshot(ctx, proto.Screenshot{ID: 0, Format: "png"})
		if err != nil {
			t.Fatal(err)
		}
		pic, err := png.Decode(bytes.NewReader(shot.PNG))
		if err != nil {
			t.Fatal(err)
		}
		hits, all := 0, 0
		for py := pic.Bounds().Min.Y; py < pic.Bounds().Max.Y; py += 8 {
			for px := pic.Bounds().Min.X; px < pic.Bounds().Max.X; px += 8 {
				r, g, b, _ := pic.At(px, py).RGBA()
				all++
				if near(int(r>>8), 40, 12) && near(int(g>>8), 60, 12) && near(int(b>>8), 220, 12) {
					hits++
				}
			}
		}
		if hits*50 < all {
			t.Errorf("%s: the preview shows the picture in %d of %d places", preview, hits, all)
		}
		probeLog(t, since, func(s string) bool { return strings.Contains(s, "camera closed after") }, 30*time.Second)
	}
}
