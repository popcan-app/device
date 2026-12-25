//go:build it && linux

package it

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestTheOwnerReadsAnAppKeptFromAgents(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &[]string{}})
	})
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"row": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE row "+id+" shown" }, 30*time.Second)
	zero := 0
	item := proto.Selector{Name: "Item 0", Exact: true, Display: &zero}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: item, TimeoutMs: 10000}); err != nil {
		t.Fatal(err)
	}
	keepFromAgents(t, probePkg)

	looks, stop := context.WithCancel(ctx)
	changed := make(chan error, 1)
	go func() {
		packages := []string{probePkg}
		for looks.Err() == nil {
			if _, err := dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &packages}); err != nil {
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
			t.Logf("read %d: %d matches, %v", i, len(r.Matches), err)
			missed++
		}
	}
	stop()
	if err := <-changed; err != nil {
		t.Errorf("a11y.set: %v", err)
	}
	if missed > 0 {
		t.Errorf("%d of %d reads missed what the display shows", missed, reads)
	}
}
