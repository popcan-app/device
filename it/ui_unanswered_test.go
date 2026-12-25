//go:build it && linux

package it

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestAWaitOutlastsALookWithoutAnAnswer(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	field := proto.Selector{Role: "textbox", Package: probePkg}
	probe(t, 0, url.Values{"login": {"one-time-code"}})
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: field, TimeoutMs: 20000}); err != nil {
		t.Fatalf("the form: %v", err)
	}
	blocked := func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"block": {"8"}})
		probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE block "+id+" pid=") }, 30*time.Second)
		time.Sleep(700 * time.Millisecond)
		t.Cleanup(func() {
			probeLog(t, since, func(s string) bool { return s == "PROBE block "+id+" done" }, 30*time.Second)
		})
	}
	t.Run("found", func(t *testing.T) {
		blocked(t)
		if _, err := dev.UiWait(ctx, proto.UIWait{Selector: field, TimeoutMs: 5000}); err != nil {
			t.Fatalf("the form of an app that answers again after 8 s: %v", err)
		}
	})
	t.Run("gone", func(t *testing.T) {
		blocked(t)
		if _, err := dev.UiWait(ctx, proto.UIWait{Selector: field, Gone: true, TimeoutMs: 5000}); !proto.IsCode(err, proto.CodeTimeout) {
			t.Fatalf("a form that is still there counts as gone: %v", err)
		}
	})
}
