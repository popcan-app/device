//go:build it && linux

package it

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestPrintOfAnAppThatHangs(t *testing.T) {
	phase(t, "")
	needPrint(t)
	ctx := ctxFor(t, 10*time.Minute)
	second := secondProbe(t)
	n := strings.TrimSuffix(fresh("hang "), dnsSuffix)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	burst := printed(t, 0, "burst", n+"burst")
	burst("ended 1 failed", 30*time.Second)
	burst("paper", 30*time.Second)
	if got := printedBy(t, second, 0, "view", n+"beside")("end", 30*time.Second); got != "completed" {
		t.Errorf("a print of another app beside one that hangs: %s", got)
	}
	layout := printedBy(t, second, 0, "hang-layout", n+"layout")
	layout("paper", 30*time.Second)
	burst("ended 2 failed", 3*time.Minute)
	if got := layout("end", 3*time.Minute); got != "failed" {
		t.Errorf("hangs in its layout: %s", got)
	}
	if got := printedBy(t, second, 0, "view", n+"after")("end", 30*time.Second); got != "completed" {
		t.Errorf("a print after a layout that hung: %s", got)
	}
	waits := printedBy(t, second, 0, "wait-cancel", n+"waits")
	if got := waits("end", 3*time.Minute); got != "failed" {
		t.Errorf("answers only once it is told to stop: %s", got)
	}
	waits("told to cancel", 10*time.Second)
	if got := printedBy(t, second, 0, "view", n+"told")("end", 30*time.Second); got != "completed" {
		t.Errorf("a print after an app was told to stop: %s", got)
	}
	burst("ended 10 failed", 3*time.Minute)
	if got := printed(t, 0, "view", n+"stuck")("end", 30*time.Second); got != "failed" {
		t.Errorf("a print of an app that still writes: %s", got)
	}
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if got := printed(t, 0, "view", n+"anew")("end", time.Minute); got != "completed" {
		t.Errorf("a print of the app's new process: %s", got)
	}
	noSpooler(t)
	if left := downloads(t, 0, n); len(left) != 4 {
		t.Errorf("in Download: %q", left)
	}
}
