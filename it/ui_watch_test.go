//go:build it && linux

package it

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestAForgottenWatchLetsTheReaderGo(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 4*time.Minute)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	off := false
	t.Cleanup(func() { _, _ = dev.UiWatch(ctxFor(t, 30*time.Second), proto.UIWatch{On: &off}) })
	since := time.Now().UnixMilli() - 1000
	reader := "PROBE reader " + probe(t, 0, url.Values{"reader": {""}}) + " "
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, reader) }, 30*time.Second)

	asked := time.Now()
	w, err := dev.UiWatch(ctx, proto.UIWatch{})
	if err != nil || !w.Watching || w.LeaseMs == 0 {
		t.Fatalf("ui.watch: %+v, %v", w, err)
	}
	probeLog(t, since, func(s string) bool { return s == reader+"true" }, 10*time.Second)
	watched := time.Now()
	changed := dev.Subscribe(16, proto.EventUIChanged)
	defer changed.Close()
	probeLog(t, watched.UnixMilli(), func(s string) bool { return s == reader+"false" }, time.Duration(w.LeaseMs)*time.Millisecond+25*time.Second)
	t.Logf("let go after %v", time.Since(asked))
	if held := time.Since(asked); held < time.Duration(w.LeaseMs)*time.Millisecond {
		t.Errorf("the reader left %v into a watch of %d ms", held, w.LeaseMs)
	}

	display := 0
	if r, err := dev.UiTree(ctx, proto.UITree{Display: &display}); err != nil || len(r.Windows) == 0 {
		t.Fatalf("the next read: %d windows, %v", len(r.Windows), err)
	}
	for len(changed.C) > 0 {
		<-changed.C
	}
	if w, err := dev.UiWatch(ctx, proto.UIWatch{}); err != nil || !w.Watching {
		t.Fatalf("the next watch: %+v, %v", w, err)
	}
	if _, err := dev.InputKey(ctx, proto.Key{Display: 0, Code: 3}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed.C:
	case <-time.After(10 * time.Second):
		t.Error("no ui.changed after the reader came back")
	}
}
