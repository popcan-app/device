//go:build it && linux

package it

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func tasksOf(t *testing.T, ctx context.Context, pkg string, user int) int {
	t.Helper()
	l, err := dev.TasksList(ctx, proto.TasksList{})
	if err != nil {
		t.Fatalf("tasks.list: %v", err)
	}
	n := 0
	for _, x := range l.Tasks {
		if x.Package == pkg && x.User == user {
			n++
		}
	}
	return n
}

func closeApp(t *testing.T, ctx context.Context, p proto.AppClose) proto.AppClosed {
	t.Helper()
	r, err := dev.AppsClose(ctx, p)
	if err != nil {
		t.Fatalf("apps.close %+v: %v", p, err)
	}
	return r
}

func closes(t *testing.T, ctx context.Context, what string, p proto.AppClose) {
	t.Helper()
	if r := closeApp(t, ctx, p); !r.Closed || r.Running || r.Kept != "" || r.Tasks == 0 || r.User != p.User {
		t.Fatalf("%s: %+v", what, r)
	}
	if n := tasksOf(t, ctx, p.Package, p.User); n != 0 {
		t.Fatalf("%s: %d tasks left", what, n)
	}
}

func stays(t *testing.T, ctx context.Context, what, kept string, p proto.AppClose) {
	t.Helper()
	if r := closeApp(t, ctx, p); r.Closed || r.Tasks != 0 || !r.Running || r.Kept != kept {
		t.Fatalf("%s: %+v, want kept %q", what, r, kept)
	}
	if tasksOf(t, ctx, p.Package, p.User) == 0 {
		t.Fatalf("%s: its task is gone", what)
	}
}

func notified(t *testing.T, ctx context.Context, category string) bool {
	t.Helper()
	l, err := dev.NotificationsList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(l.Notifications, func(n proto.Notification) bool { return n.Package == probePkg && n.Category == category })
}

func probeUp(t *testing.T, display int) {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, display, url.Values{"reader": {""}})
	probeLog(t, since, func(s string) bool { return strings.Contains(s, "reader "+id) }, 30*time.Second)
}

func TestCloseIsASwipe(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if err := dev.Hello().Require(proto.FeatureAppClose); err != nil {
		t.Fatal(err)
	}
	installProbe(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
	app := proto.AppClose{Package: probePkg}

	t.Run("the alarm of a closed app still fires", func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"alarm": {"15"}})
		probeLog(t, since, func(s string) bool { return strings.HasSuffix(s, "alarm set "+id) }, 20*time.Second)
		closes(t, ctx, "on the main screen", app)
		probeLog(t, since, func(s string) bool { return strings.HasSuffix(s, "alarm fired "+id) }, 2*time.Minute)
	})
	t.Run("a frozen app", func(t *testing.T) {
		probeUp(t, d.ID)
		if f, err := dev.AppsFreeze(ctx, proto.AppFreeze{Package: probePkg, Frozen: proto.Bool(true)}); err != nil || len(f.PIDs) == 0 {
			t.Fatalf("freeze: %+v %v", f, err)
		}
		closes(t, ctx, "frozen", app)
	})
	t.Run("in front where somebody looks", func(t *testing.T) {
		probeUp(t, d.ID)
		watched := proto.AppClose{Package: probePkg, Watched: []int{d.ID}}
		stays(t, ctx, "watched", proto.KeptFront, watched)
		watched.Watched = []int{0}
		closes(t, ctx, "another display is watched", watched)
	})
	t.Run("with a foreground service", func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, d.ID, url.Values{"stay": {""}})
		probeLog(t, since, func(s string) bool { return strings.HasSuffix(s, "stays "+id) }, 20*time.Second)
		stays(t, ctx, "the service runs", proto.KeptService, app)
		probe(t, d.ID, url.Values{"leave": {""}})
		eventually(t, 20*time.Second, "the app closes once the service is gone", func() bool {
			r := closeApp(t, ctx, app)
			return r.Closed && r.Kept == ""
		})
	})
	t.Run("while it plays", func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, d.ID, url.Values{"tone": {"440"}, "seconds": {"8"}})
		probeLog(t, since, func(s string) bool { return strings.Contains(s, "tone "+id+" started") }, 20*time.Second)
		stays(t, ctx, "the tone plays", proto.KeptPlaying, app)
		probeLog(t, since, func(s string) bool { return strings.Contains(s, "tone "+id+" done") }, 30*time.Second)
		closes(t, ctx, "the tone is over", app)
	})
	t.Run("in a call", func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, d.ID, url.Values{"call": {"on"}})
		probeLog(t, since, func(s string) bool { return strings.HasSuffix(s, "call "+id+" true") }, 20*time.Second)
		eventually(t, 10*time.Second, "the call keeps the app", func() bool { return notified(t, ctx, "call") })
		stays(t, ctx, "the call is shown", proto.KeptCall, app)
		probe(t, d.ID, url.Values{"call": {"off"}})
		eventually(t, 20*time.Second, "the call is gone", func() bool { return !notified(t, ctx, "call") })
		closes(t, ctx, "the call is over", app)
	})
	t.Run("the moment it starts, and opened again", func(t *testing.T) {
		for range 5 {
			if _, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Display: d.ID, Package: probePkg}); err != nil {
				t.Fatal(err)
			}
			closes(t, ctx, "while it starts", app)
			probeUp(t, 0)
			closes(t, ctx, "the next one", app)
		}
	})
	t.Run("without a task", func(t *testing.T) {
		if r := closeApp(t, ctx, app); !r.Closed || r.Tasks != 0 || r.Running {
			t.Fatalf("closed already: %+v", r)
		}
	})
}

func TestCloseKeepsToOneUser(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	installProbe(t)
	user := cloneProfile(t, "it-close", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	own, clone := proto.AppClose{Package: probePkg}, proto.AppClose{Package: probePkg, User: user}
	both := func() {
		t.Helper()
		probeUp(t, 0)
		probeIn(t, user, url.Values{"reader": {""}}, "reader")
	}
	both()
	closes(t, ctx, "the clone", clone)
	if tasksOf(t, ctx, probePkg, 0) == 0 {
		t.Fatal("closing the clone took the main user's app")
	}
	both()
	closes(t, ctx, "the main user's app", own)
	if tasksOf(t, ctx, probePkg, user) == 0 {
		t.Fatal("closing the main user's app took the clone's")
	}
	stays(t, ctx, "the clone is in front", proto.KeptFront, proto.AppClose{Package: probePkg, User: user, Watched: []int{0}})
	probeIn(t, user, url.Values{"session": {"playing"}}, "session")
	stays(t, ctx, "the clone's media session plays", proto.KeptPlaying, clone)
	probeUp(t, 0)
	closes(t, ctx, "the main user's app beside it", own)
	probeIn(t, user, url.Values{"session": {"paused"}}, "session")
	closes(t, ctx, "the clone at last", clone)
}

func TestCloseRefuses(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, time.Minute)
	running := func() bool {
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: "app.popcan.device"})
		return err == nil && slices.ContainsFunc(r.Processes, func(p proto.Process) bool { return p.User == 0 })
	}
	for _, c := range []struct {
		p    proto.AppClose
		code string
	}{
		{proto.AppClose{Package: "app.popcan.device"}, proto.CodeRejected},
		{proto.AppClose{Package: "com.android.settings"}, proto.CodeRejected},
		{proto.AppClose{Package: "org.chromium.chrome"}, proto.CodeRejected},
		{proto.AppClose{Package: "app.popcan.none"}, proto.CodeNotFound},
		{proto.AppClose{Package: probePkg, User: 998}, proto.CodeNotFound},
		{proto.AppClose{Package: probePkg, Watched: []int{-1}}, proto.CodeBadParams},
	} {
		if _, err := dev.AppsClose(ctx, c.p); !proto.IsCode(err, c.code) {
			t.Errorf("apps.close %+v: %v, want %s", c.p, err, c.code)
		}
	}
	if !running() {
		t.Error("the system app is gone")
	}
}
