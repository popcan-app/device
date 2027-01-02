//go:build it && linux

package it

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestStartsOfApps(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 8*time.Minute)
	if !dev.Hello().Has(proto.FeatureAppEnded) {
		t.Error("no feature appEnded")
	}
	// An app that may draw over others may also start activities from the background, and then no dead window stays.
	no := false
	if _, err := dev.AppsAccessSet(ctx, proto.AppAccessSet{Package: probePkg, Overlay: &no}); err != nil {
		t.Fatal(err)
	}
	const own = "app.popcan.probe.Ends$Refused"
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
		_ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID})
	})
	for _, c := range []struct {
		activity string
		display  int
		started  bool
		want     *proto.AppEnded
	}{
		{"Crash", 0, false, &proto.AppEnded{Kind: "crash", Error: own, Own: true}},
		{"Plain", 0, false, &proto.AppEnded{Kind: "crash", Error: "java.lang.IllegalStateException"}},
		{"Missing", 0, false, &proto.AppEnded{Kind: "missing", Error: "java.lang.UnsatisfiedLinkError"}},
		{"Refuse", 0, false, &proto.AppEnded{Kind: "crash", Error: own, Own: true, Cleared: true}},
		{"Quit", 0, false, &proto.AppEnded{Kind: "quit", Cleared: true}},
		{"Refuse", d.ID, false, &proto.AppEnded{Kind: "crash", Error: own, Own: true}},
		{"Slow", 0, true, &proto.AppEnded{Kind: "crash", Error: own, Own: true}},
		{"Late", 0, true, nil},
		{"Again", 0, true, nil},
		{"Door", 0, true, nil},
	} {
		t.Run(c.activity, func(t *testing.T) {
			got, closed := startOf(t, 0, c.display, c.activity, c.started)
			// Android starts the second process after all now and then, and then the app is there.
			for n := 0; n < 4 && !closed && c.want != nil && c.want.Cleared; n++ {
				if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
					t.Fatal(err)
				}
				// An app that was just seen may start activities for a while.
				time.Sleep(11 * time.Second)
				got, closed = startOf(t, 0, c.display, c.activity, c.started)
			}
			if c.want == nil {
				if closed {
					t.Fatalf("an app that stays is told as closed: %+v", got)
				}
				return
			}
			if !closed {
				t.Fatal("no apps.ended")
			}
			if got.Display != c.display || got.Kind != c.want.Kind || got.Error != c.want.Error || got.Own != c.want.Own || got.Cleared != c.want.Cleared {
				t.Errorf("apps.ended: %+v, want %+v", got, *c.want)
			}
			if got.AfterMs < 0 || got.AfterMs > 15000 {
				t.Errorf("apps.ended: %+v", got)
			}
			l, err := dev.TasksList(ctx, proto.TasksList{Display: &c.display})
			if err != nil {
				t.Fatal(err)
			}
			for _, task := range l.Tasks {
				if task.Package == probePkg {
					t.Errorf("its window is still there: %+v", task)
				}
			}
		})
	}
}

func startOf(t *testing.T, user, display int, activity string, starts bool) (proto.AppEnded, bool) {
	t.Helper()
	ctx := ctxFor(t, time.Minute)
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	sub := dev.Subscribe(64, "apps.*")
	defer sub.Close()
	if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Display: display, Package: probePkg, User: user, Activity: "app.popcan.probe.Ends$" + activity}); err != nil {
		t.Fatal(err)
	}
	if starts {
		if s, ok := nextEvent[proto.AppStarted](t, sub, proto.EventAppStarted, 12*time.Second); !ok || s.Package != probePkg || s.Display != display || s.User != user {
			t.Fatalf("apps.started: %+v %v", s, ok)
		}
	}
	got, closed := nextEvent[proto.AppEnded](t, sub, proto.EventAppEnded, 12*time.Second)
	if closed && (got.Package != probePkg || got.User != user) {
		t.Errorf("apps.ended: %+v", got)
	}
	return got, closed
}

func TestStartsOfACopy(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	user := cloneProfile(t, "it-starts", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	if got, closed := startOf(t, user, 0, "Crash", false); !closed || got.Kind != "crash" || got.Error != "app.popcan.probe.Ends$Refused" || !got.Own {
		t.Errorf("apps.ended of a copy: %+v %v", got, closed)
	}
	if _, closed := startOf(t, user, 0, "Late", true); closed {
		t.Error("a copy that stays is told as closed")
	}
}

func TestAppsThatLeaveAreNoFailure(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 6*time.Minute)
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
	})
	launch := func(activity string) *proto.Subscription {
		t.Helper()
		if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
			t.Fatal(err)
		}
		sub := dev.Subscribe(64, "apps.*")
		t.Cleanup(sub.Close)
		if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Package: probePkg, Activity: "app.popcan.probe.Ends$" + activity}); err != nil {
			t.Fatal(err)
		}
		return sub
	}
	gone := func(what, activity string, sub *proto.Subscription) {
		t.Helper()
		if got, closed := nextEvent[proto.AppEnded](t, sub, proto.EventAppEnded, 8*time.Second); closed {
			t.Errorf("%s is told as a failure: %+v", what, got)
		}
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Processes {
			if p.Process == probePkg+":"+strings.ToLower(activity) {
				t.Errorf("%s still runs", what)
			}
		}
	}
	sub := launch("Leave")
	if _, ok := nextEvent[proto.AppStarted](t, sub, proto.EventAppStarted, 12*time.Second); !ok {
		t.Fatal("no apps.started")
	}
	if _, err := dev.InputTap(ctx, proto.Tap{X: 500, Y: 1200}); err != nil {
		t.Fatal(err)
	}
	gone("an app that quits at a touch", "Leave", sub)
	gone("an app that opens another one and quits", "Pass", launch("Pass"))
	gone("an app that opens the one it came from and quits", "Pass", launch("Pass"))
	second := secondProbe(t)
	for _, before := range []bool{false, true} {
		for _, activity := range []string{"Over", "Hurry", "Page"} {
			secondInFront(t, second, before)
			gone(fmt.Sprintf("%s with the other app there before %v", activity, before), activity, launch(activity))
		}
	}
}

func TestAppsThatQuitAreToldOverAnotherApp(t *testing.T) {
	phase(t, "")
	second := secondProbe(t)
	t.Cleanup(func() {
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
	})
	for _, before := range []bool{false, true} {
		for _, activity := range []string{"Exit", "Shut"} {
			secondInFront(t, second, before)
			if got, closed := startOf(t, 0, 0, activity, false); !closed || got.Kind != "quit" {
				t.Errorf("%s with another app there before %v: %+v %v", activity, before, got, closed)
			}
		}
	}
}

func secondInFront(t *testing.T, second string, there bool) {
	t.Helper()
	ctx := ctxFor(t, time.Minute)
	for _, pkg := range []string{probePkg, second} {
		if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: pkg}); err != nil {
			t.Fatal(err)
		}
	}
	if !there {
		return
	}
	sub := dev.Subscribe(64, "apps.*")
	defer sub.Close()
	if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Package: second}); err != nil {
		t.Fatal(err)
	}
	if s, ok := nextEvent[proto.AppStarted](t, sub, proto.EventAppStarted, 20*time.Second); !ok || s.Package != second {
		t.Fatalf("the other app did not start: %+v %v", s, ok)
	}
}
