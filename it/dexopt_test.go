//go:build it && linux

package it

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func dexoptEnds(ctx context.Context, t *testing.T, limit time.Duration) proto.DexoptState {
	t.Helper()
	for end := time.Now().Add(limit); ; time.Sleep(time.Second) {
		st, err := dev.PackagesDexoptState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Running || time.Now().After(end) {
			return st
		}
	}
}

func dexoptLog(ctx context.Context, t *testing.T, since int64, text string) (n int) {
	t.Helper()
	log, err := dev.LogsRead(ctx, proto.LogFilter{Since: since, Max: 2000, Tags: []string{"artd"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range log.Entries {
		if strings.Contains(e.Message, text) {
			n++
		}
	}
	return n
}

func TestDexopt(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 12*time.Minute)
	if err := dev.Hello().Require(proto.FeatureDexopt); err != nil {
		t.Fatal(err)
	}
	st, err := dev.PackagesDexopt(ctx)
	if err != nil || !st.Started || !st.Running {
		t.Fatalf("start: %+v %v", st, err)
	}
	if again, err := dev.PackagesDexopt(ctx); err != nil || !again.Started || again.Running && again.StartedAt != st.StartedAt {
		t.Fatalf("second start: %+v %v", again, err)
	}
	for limit := time.Now().Add(2 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		if dexoptLog(ctx, t, st.StartedAt, "dex2oat") > 0 {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("no dex2oat within 2 minutes")
		}
	}
	if _, err := dev.PackagesDexoptCancel(ctx); err != nil {
		t.Fatal(err)
	}
	end := dexoptEnds(ctx, t, time.Minute)
	t.Logf("cancelled in %v: %+v", time.Duration(end.EndedAt-end.StartedAt)*time.Millisecond, end)
	if end.Running || end.Result != proto.DexoptCancelled {
		t.Fatalf("a cancelled compilation: %+v", end)
	}
	if _, err := dev.PackagesDexopt(ctx); err != nil {
		t.Fatal(err)
	}
	end = dexoptEnds(ctx, t, 8*time.Minute)
	t.Logf("compiled in %v: %+v", time.Duration(end.EndedAt-end.StartedAt)*time.Millisecond, end)
	if end.Running {
		if _, err := dev.PackagesDexoptCancel(ctx); err != nil {
			t.Error(err)
		}
	}
	if end.Result != proto.DexoptDone {
		t.Errorf("a compilation after a cancelled one: %+v", end)
	}
	compiled := dexoptLog(ctx, t, st.StartedAt, "dex2oat returned code 0")
	t.Logf("%d files compiled", compiled)
	if compiled == 0 {
		t.Error("the jobs compiled nothing")
	}
}
