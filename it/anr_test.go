//go:build it && linux

package it

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestDumpableRestore(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"dump": {""}})
	prefix := "PROBE dump " + id + " "
	if set := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix+"set2=") }, 30*time.Second); !strings.HasPrefix(set, prefix+"set2=ok ") {
		t.Fatalf("prctl(PR_SET_DUMPABLE, 2) in an app: %q, want set2=ok", set)
	}
	started := strings.TrimPrefix(probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix+"pid=") }, 30*time.Second), prefix)
	alive := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix+"alive ") }, 30*time.Second)
	if want := prefix + "alive " + started; alive != want {
		t.Fatalf("got %q, want %q", alive, want)
	}
	noDumpableAbort(t, since)
}

func TestANRKeepsSystemServer(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"block": {"25"}})
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE block "+id+" pid=") }, 30*time.Second)
	time.Sleep(time.Second)
	nowait := false
	for range 2 {
		if _, err := dev.InputTap(ctxFor(t, time.Minute), proto.Tap{Display: 0, X: 540, Y: 1200, Wait: &nowait}); err != nil {
			t.Fatalf("input.tap: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	anr := amEntry(t, since, func(s string) bool { return strings.HasPrefix(s, "ANR in "+probePkg) }, 90*time.Second)
	amEntry(t, since, func(s string) bool { return strings.HasPrefix(s, "Completed ANR of "+probePkg) }, 90*time.Second)
	time.Sleep(10 * time.Second)
	r, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Tag: "ActivityManager", Since: since, Max: 5000, Buffers: []string{"main", "system"}})
	if err != nil {
		t.Fatalf("logs.read: %v", err)
	}
	for _, e := range r.Entries {
		if e.PID != anr.PID {
			t.Fatalf("ActivityManager logged from pid %d after the ANR in pid %d: system_server restarted (%q)", e.PID, anr.PID, e.Message)
		}
	}
	noDumpableAbort(t, since)
}

func amEntry(t *testing.T, since int64, match func(string) bool, timeout time.Duration) proto.LogEntry {
	t.Helper()
	ctx := ctxFor(t, timeout)
	for {
		r, err := dev.LogsRead(ctx, proto.LogFilter{Tag: "ActivityManager", Since: since, Max: 5000, Buffers: []string{"main", "system"}})
		if err == nil {
			for _, e := range r.Entries {
				if match(e.Message) {
					return e
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no matching ActivityManager line")
		case <-time.After(time.Second):
		}
	}
}

func noDumpableAbort(t *testing.T, since int64) {
	t.Helper()
	r, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Tag: "libc", Level: "F", Since: since, Max: 100, Buffers: []string{"main", "crash"}})
	if err != nil {
		t.Fatalf("logs.read: %v", err)
	}
	for _, e := range r.Entries {
		if strings.Contains(e.Message, "dumpable") {
			t.Fatalf("pid %d aborted: %s", e.PID, e.Message)
		}
	}
}
