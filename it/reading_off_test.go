//go:build it && linux

package it

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestOffEndsTheReadsThatRun(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
	})
	setReading(t, proto.ReadingHidden)
	item := row(t, 0)
	never := item
	never.Name = "Nothing is called this"

	for _, mode := range []string{proto.ReadingHidden, proto.ReadingVisible} {
		setReading(t, mode)
		waited := make(chan error, 1)
		go func() {
			_, err := dev.UiWait(ctx, proto.UIWait{Selector: never, TimeoutMs: 60000})
			waited <- err
		}()
		time.Sleep(time.Second)
		began := time.Now()
		if _, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingOff}); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s: off took %v while a read ran", mode, took)
		}
		if err := <-waited; !proto.IsCode(err, proto.CodeReadingOff) || time.Since(began) > 5*time.Second {
			t.Errorf("%s: a wait that ran ended after %v with %v", mode, time.Since(began), err)
		}

		full, refused, half := 0, 0, 0
		for i := range 20 {
			setReading(t, mode)
			if _, err := dev.UiFind(ctx, proto.UIFind{Selector: item}); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					r, err := dev.UiFind(ctx, proto.UIFind{Selector: item})
					switch {
					case proto.IsCode(err, proto.CodeReadingOff):
						refused++
						return
					case err != nil || len(r.Matches) != 1:
						t.Logf("%s, round %d: %d matches, %v", mode, i, len(r.Matches), err)
						half++
						return
					}
					full++
				}
			}()
			time.Sleep(time.Duration(20+7*i) * time.Millisecond)
			if _, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingOff}); err != nil {
				t.Fatal(err)
			}
			<-done
		}
		t.Logf("%s: %d full answers, %d refused, %d neither", mode, full, refused, half)
		if half > 0 {
			t.Errorf("%s: %d reads answered with less than the display shows", mode, half)
		}
	}
}

func TestAPageIsReadWhileHidden(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	web, _ := serveLinks(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_ = dev.DisplayRemove(ctx, proto.DisplayRef{ID: d.ID})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg})
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden})
	})
	setReading(t, proto.ReadingOff)
	setReading(t, proto.ReadingHidden)
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: d.ID, URL: web + "/hidden"}); err != nil {
		t.Fatal(err)
	}
	link := proto.Selector{Name: "Link 1", Exact: true, Display: &d.ID}
	began := time.Now()
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: link, TimeoutMs: 60000}); err != nil {
		t.Fatalf("the page's content: %v", err)
	}
	t.Logf("the page was read after %v", time.Since(began).Round(time.Millisecond))
	read := time.Now()
	since := read.UnixMilli() - 1000
	reader, listed := noticed(t)
	if reader != "true" || listed != "true" {
		t.Errorf("after a page: an app sees reader %s, listed %s", reader, listed)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE reader ") && strings.HasSuffix(s, " false") }, 40*time.Second)
	t.Logf("let go after %v", time.Since(read).Round(time.Millisecond))
	if reader, listed := noticed(t); reader != "false" || listed != "false" {
		t.Errorf("15 s after a page: an app sees reader %s, listed %s", reader, listed)
	}
}
