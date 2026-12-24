//go:build it && linux

package it

import (
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestStopChangesAnAccess(t *testing.T) {
	phase(t, "stop")
	yes := true
	a, err := dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Overlay: &yes})
	if err != nil || !a.Overlay {
		t.Fatalf("overlay access: %+v %v", a, err)
	}
}

func TestRestartKeepsTheLastChange(t *testing.T) {
	phase(t, "restart")
	a, err := dev.AppsAccess(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
	if err != nil || !a.Overlay {
		t.Fatalf("an access changed right before the stop is lost: %+v %v", a, err)
	}
	no := false
	if _, err := dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, Overlay: &no}); err != nil {
		t.Fatalf("overlay access off: %v", err)
	}
}
