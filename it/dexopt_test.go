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
	end := dexoptEnds(ctx, t, 8*time.Minute)
	if end.Running {
		t.Logf("still compiling after 8 minutes")
	} else {
		t.Logf("compiled in %v: %s", time.Duration(end.EndedAt-end.StartedAt)*time.Millisecond, end.Result)
		if end.Result != proto.DexoptDone {
			t.Errorf("result %q", end.Result)
		}
		if _, err := dev.PackagesDexopt(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := dev.PackagesDexoptCancel(ctx); err != nil {
		t.Fatal(err)
	}
	if end = dexoptEnds(ctx, t, time.Minute); end.Running {
		t.Fatalf("a cancelled compilation still runs: %+v", end)
	}
	t.Logf("cancelled in %v: %s", time.Duration(end.EndedAt-end.StartedAt)*time.Millisecond, end.Result)
	log, err := dev.LogsRead(ctx, proto.LogFilter{Since: st.StartedAt, Max: 2000, Tags: []string{"artd"}})
	if err != nil {
		t.Fatal(err)
	}
	compiled := 0
	for _, e := range log.Entries {
		if strings.Contains(e.Message, "dex2oat returned code 0") {
			compiled++
		}
	}
	t.Logf("%d files compiled", compiled)
	if compiled == 0 {
		t.Error("the job compiled nothing")
	}
}
