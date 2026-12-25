//go:build it && linux

package it

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func row(t *testing.T, display int) proto.Selector {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, display, url.Values{"row": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE row "+id+" shown" }, 30*time.Second)
	item := proto.Selector{Name: "Item 0", Exact: true, Display: &display}
	if _, err := dev.UiWait(ctxFor(t, time.Minute), proto.UIWait{Selector: item, TimeoutMs: 10000}); err != nil {
		t.Fatal(err)
	}
	return item
}

func TestTheOwnerReadsBesideAKeptApp(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_ = dev.DisplayRemove(ctx, proto.DisplayRef{ID: d.ID})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg})
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden, ExcludePackages: &[]string{}})
	})
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: chromiumPkg}); err != nil {
		t.Fatal(err)
	}
	item := row(t, d.ID)

	for _, mode := range []string{proto.ReadingHidden, proto.ReadingVisible} {
		keepFromAgents(t)
		setReading(t, mode)
		keepFromAgents(t, chromiumPkg)
		zero := 0
		_, err := dev.UiTree(ctx, proto.UITree{Display: &zero})
		excluded(t, mode+": ui.tree of the kept app", err)

		looks, stop := context.WithCancel(ctx)
		changed := make(chan error, 1)
		go func() {
			lists := [][]string{{chromiumPkg}, {}}
			for i := 0; looks.Err() == nil; i++ {
				if _, err := dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &lists[i%len(lists)]}); err != nil {
					changed <- err
					return
				}
			}
			changed <- nil
		}()
		missed := 0
		const reads = 40
		for i := range reads {
			r, err := dev.UiFind(ctx, proto.UIFind{Selector: item})
			if err != nil || len(r.Matches) != 1 {
				t.Logf("%s, read %d: %d matches, %v", mode, i, len(r.Matches), err)
				missed++
			}
		}
		stop()
		if err := <-changed; err != nil {
			t.Errorf("%s: a11y.set: %v", mode, err)
		}
		if missed > 0 {
			t.Errorf("%s: %d of %d reads missed what the display shows", mode, missed, reads)
		}
	}
}
