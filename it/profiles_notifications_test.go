//go:build it && linux

package it

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func postIn(t *testing.T, posted *proto.Subscription, user int) proto.Notification {
	t.Helper()
	if r, err := dev.DisplayLaunch(ctxFor(t, time.Minute), proto.DisplayLaunch{Package: probePkg, User: user, URI: "popcanprobe://run?" + url.Values{"notify": {"1"}}.Encode()}); err != nil || r.User != user {
		t.Fatalf("the probe of user %d: %+v %v", user, r, err)
	}
	late := time.After(time.Minute)
	for {
		select {
		case <-late:
			t.Fatalf("no notification of user %d", user)
		case e := <-posted.C:
			if n, err := proto.DecodeEvent[proto.Notification](e); err == nil && n.Package == probePkg && n.Title == "Ada" && n.User == user {
				return n
			}
		}
	}
}

func shownFor(t *testing.T) (users []int) {
	t.Helper()
	l, err := dev.NotificationsList(ctxFor(t, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range l.Notifications {
		if n.Package == probePkg && n.Title == "Ada" {
			users = append(users, n.User)
		}
	}
	slices.Sort(users)
	return users
}

func TestNotificationsOfACopy(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if err := dev.Hello().Require(proto.FeatureNotificationUsers); err != nil {
		t.Fatal(err)
	}
	keepPolicy(t)
	user := cloneProfile(t, "it-notes", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int{0, user} {
		if _, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: probePkg, User: u, Group: "notifications", Level: proto.PermissionAllow}); err != nil {
			t.Fatal(err)
		}
	}
	uid, err := uidOf(ctx, probePkg)
	if err != nil {
		t.Fatal(err)
	}
	says := func(since int64, user int, text string) bool {
		t.Helper()
		of := uid%perUser + user*perUser
		l, err := dev.LogsRead(ctx, proto.LogFilter{UID: &of, Tag: "PopcanProbe", Since: since})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(l.Entries, func(e proto.LogEntry) bool { return strings.Contains(e.Message, text) })
	}
	posted := dev.Subscribe(256, proto.EventNotificationPosted)
	defer posted.Close()
	removed := dev.Subscribe(256, proto.EventNotificationRemoved)
	defer removed.Close()
	since := time.Now().UnixMilli() - 1000
	main, copied := postIn(t, posted, 0), postIn(t, posted, user)
	if main.Key == copied.Key || main.AppLabel == "" || copied.AppLabel != main.AppLabel {
		t.Errorf("main %+v, copy %+v", main, copied)
	}
	if got := shownFor(t); !slices.Equal(got, []int{0, user}) {
		t.Fatalf("listed for users %v", got)
	}

	for _, c := range []struct {
		key   string
		wrong int
	}{{main.Key, user}, {copied.Key, 0}} {
		_, icon := dev.NotificationsIcon(ctx, proto.NotificationIconRequest{Key: c.key, User: c.wrong})
		for name, err := range map[string]error{
			"icon":    icon,
			"open":    dev.NotificationsOpen(ctx, proto.NotificationKey{Key: c.key, User: c.wrong}),
			"action":  dev.NotificationsAction(ctx, proto.NotificationActionRequest{Key: c.key, User: c.wrong}),
			"dismiss": dev.NotificationsDismiss(ctx, proto.NotificationDismiss{Key: c.key, User: c.wrong}),
			"snooze":  dev.NotificationsSnooze(ctx, proto.NotificationSnooze{Key: c.key, User: c.wrong, Ms: 60000}),
		} {
			if !proto.IsCode(err, proto.CodeNotFound) {
				t.Errorf("%s of %s as user %d: %v, want not_found", name, c.key, c.wrong, err)
			}
		}
	}
	for _, which := range []string{"small", "app"} {
		if i, err := dev.NotificationsIcon(ctx, proto.NotificationIconRequest{Key: copied.Key, User: user, Which: which}); err != nil || i.User != user || len(i.PNG) == 0 {
			t.Errorf("the %s icon of the copy: %+v %v", which, i.User, err)
		}
	}

	if err := dev.NotificationsAction(ctx, proto.NotificationActionRequest{Key: copied.Key, User: user, Index: 1, Inputs: map[string]string{"text": "to the copy"}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "the copy gets the reply", func() bool { return says(since, user, "action reply text=to the copy") })
	if says(since, 0, "text=to the copy") {
		t.Error("the main user's app got the reply too")
	}

	func() {
		defer keepFromAgents(t)
		keepFromAgents(t, probePkg)
		agent := proto.AsAgent(ctx)
		if l, err := dev.NotificationsList(agent); err != nil || slices.ContainsFunc(l.Notifications, func(n proto.Notification) bool { return n.Package == probePkg }) {
			t.Errorf("an agent sees the kept app's notifications: %v", err)
		}
		ref := proto.PackageRef{Package: probePkg, User: user}
		_, perms := dev.AppsPermissions(agent, ref)
		_, permsSet := dev.AppsPermissionsSet(agent, proto.AppPermissionSet{Package: probePkg, User: user, Group: "camera", Level: proto.PermissionUse})
		_, access := dev.AppsAccess(agent, ref)
		_, stop := dev.AppsStop(agent, ref)
		_, clearData := dev.AppsClearData(agent, ref)
		for name, err := range map[string]error{
			"open":          dev.NotificationsOpen(agent, proto.NotificationKey{Key: copied.Key, User: user}),
			"dismiss":       dev.NotificationsDismiss(agent, proto.NotificationDismiss{Key: copied.Key, User: user}),
			"permissions":   perms,
			"permissionSet": permsSet,
			"access":        access,
			"stop":          stop,
			"clearData":     clearData,
		} {
			excluded(t, name+" of the kept app's copy", err)
		}
		if err := dev.NotificationsDismiss(agent, proto.NotificationDismiss{All: true, User: user}); err != nil {
			t.Error(err)
		}
		time.Sleep(time.Second)
		if got := shownFor(t); !slices.Equal(got, []int{0, user}) {
			t.Errorf("after an agent cleared all: users %v", got)
		}
	}()

	if err := dev.NotificationsDismiss(ctx, proto.NotificationDismiss{All: true, User: user}); err != nil {
		t.Fatal(err)
	}
	late := time.After(20 * time.Second)
	for gone := false; !gone; {
		select {
		case <-late:
			t.Fatal("no notification.removed for the copy")
		case e := <-removed.C:
			if r, err := proto.DecodeEvent[proto.NotificationRemoved](e); err == nil && r.Key == copied.Key {
				if gone = true; r.User != user {
					t.Errorf("removed of user %d, want %d", r.User, user)
				}
			}
		}
	}
	if got := shownFor(t); !slices.Equal(got, []int{0}) {
		t.Errorf("after clearing the copy's: users %v", got)
	}

	copied = postIn(t, posted, user)
	since = time.Now().UnixMilli()
	if err := dev.NotificationsOpen(ctx, proto.NotificationKey{Key: copied.Key, User: user}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "the copy opens", func() bool { return says(since, user, "opened from notification") })
	if says(since, 0, "opened from notification") {
		t.Error("the main user's app opened too")
	}
	if err := dev.NotificationsDismiss(ctx, proto.NotificationDismiss{All: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 20*time.Second, "the main user's is cleared", func() bool { return len(shownFor(t)) == 0 })
}

func TestNotificationsRightAfterAnInstall(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	keepPolicy(t)
	user := cloneProfile(t, "it-first-note", true)
	posted := dev.Subscribe(256, proto.EventNotificationPosted)
	defer posted.Close()
	for range 5 {
		start := time.Now()
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
			t.Fatal(err)
		}
		t.Logf("installed in %v", time.Since(start).Round(time.Millisecond))
		if _, err := dev.AppsPermissionsSet(ctx, proto.AppPermissionSet{Package: probePkg, User: user, Group: "notifications", Level: proto.PermissionAllow}); err != nil {
			t.Fatal(err)
		}
		postIn(t, posted, user)
		time.Sleep(time.Second)
		if got := shownFor(t); !slices.Contains(got, user) {
			t.Errorf("the first notification of a copy is gone, listed for users %v", got)
		}
		if _, err := dev.PackagesUninstall(ctx, proto.Uninstall{Package: probePkg, User: user}); err != nil {
			t.Fatal(err)
		}
	}
}
