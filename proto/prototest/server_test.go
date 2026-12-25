package prototest

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestServer(t *testing.T) {
	s := New(Default())
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	posted := c.Subscribe(2, proto.EventNotificationPosted)
	call := proto.Notification{Key: "n1", Package: "app.example", Importance: 4, Category: "call", FullScreen: true,
		Channel: &proto.NotificationChannel{ID: "calls", Importance: 4}}
	s.PostNotification(proto.Notification{Key: "n1", Package: "app.example"})
	s.PostNotification(call)
	<-posted.C
	if n, err := proto.DecodeEvent[proto.Notification](<-posted.C); err != nil || n.Importance != 4 || !n.FullScreen || n.Category != "call" || n.Channel.Importance != 4 {
		t.Fatalf("%+v %v", n, err)
	}
	if l, err := c.NotificationsList(ctx); err != nil || len(l.Notifications) != 1 || !l.Notifications[0].FullScreen {
		t.Fatalf("%+v %v", l, err)
	}
	removed := c.Subscribe(1, proto.EventNotificationRemoved)
	if err := c.NotificationsDismiss(ctx, proto.NotificationDismiss{Key: "n1"}); err != nil {
		t.Fatal(err)
	}
	if e := <-removed.C; e.Name != proto.EventNotificationRemoved || len(s.State().Notifications) != 0 {
		t.Fatalf("%+v", e)
	}
	if err := c.NotificationsDismiss(ctx, proto.NotificationDismiss{Key: "n1"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("err = %v", err)
	}
	s.Handle("ime.commit", func(c *Call) (any, error) { return nil, &proto.Error{Code: proto.CodeNoEditor} })
	if err := c.ImeCommit(ctx, proto.ImeText{Text: "x"}); !proto.IsCode(err, proto.CodeNoEditor) {
		t.Fatalf("err = %v", err)
	}
	calls := s.Calls()
	if len(calls) != 4 || calls[3] != "ime.commit" {
		t.Fatalf("calls %v", calls)
	}
	if _, err := c.FilesMkdir(ctx, proto.FilePath{Path: "/a/b"}); err != nil {
		t.Fatal(err)
	}
	if e, err := c.FilesStat(ctx, proto.FilePath{Path: "/a"}); err != nil || e.Type != "dir" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := c.FilesDelete(ctx, proto.FileDelete{Path: "/a"}); err != nil {
		t.Fatalf("empty tree: %v", err)
	}
	if r, err := c.ContactsVisibilitySet(ctx, proto.ContactsVisibility{Package: "app.example", Mode: proto.VisibilitySome, Groups: []string{"Family"}}); err != nil || r.Mode != proto.VisibilitySome || len(r.Groups) != 1 || r.Created == nil || *r.Created != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := c.ContactsVisibilitySet(ctx, proto.ContactsVisibility{Package: "app.example", Mode: proto.VisibilityNone, Contacts: []string{"c1"}}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("err = %v", err)
	}
	if l, err := c.ContactsVisibilityList(ctx); err != nil || len(l.Apps) != 1 || l.Apps[0].Package != "app.example" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := c.ContactsVisibilitySet(ctx, proto.ContactsVisibility{Package: "app.example", Mode: proto.VisibilityAll}); err != nil {
		t.Fatal(err)
	}
	if l, _ := c.ContactsVisibilityList(ctx); len(l.Apps) != 0 {
		t.Fatalf("%+v", l)
	}
}

func TestReady(t *testing.T) {
	st := Default()
	st.Hello.Ready, st.Device.Ready = false, false
	s := New(st)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if h := c.Hello(); !h.Has(proto.FeatureReady) || h.Ready {
		t.Fatalf("hello %+v", h)
	}
	ready := c.Subscribe(1, proto.EventDeviceReady)
	apps := make(chan []proto.App, 1)
	go func() {
		l, err := c.AppsList(ctx, proto.AppsList{})
		if err != nil {
			t.Error(err)
		}
		apps <- l.Apps
	}()
	waited := make(chan error, 1)
	go func() { waited <- c.WaitReady(ctx) }()
	select {
	case <-apps:
		t.Fatal("apps.list answered before ready")
	case <-waited:
		t.Fatal("WaitReady returned before ready")
	case <-time.After(100 * time.Millisecond):
	}
	s.SetReady()
	if e := <-ready.C; e.Name != proto.EventDeviceReady {
		t.Fatalf("%+v", e)
	}
	if l := <-apps; len(l) != 1 {
		t.Fatalf("apps %+v", l)
	}
	if err := <-waited; err != nil {
		t.Fatal(err)
	}
	if d, err := c.DeviceState(ctx); err != nil || !d.Ready {
		t.Fatalf("%+v %v", d, err)
	}

	st.ReadyWait = 10 * time.Millisecond
	s2 := New(st)
	defer s2.Close()
	c2, err := proto.Dial(ctx, s2.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, err := c2.AppsList(ctx, proto.AppsList{}); !proto.IsCode(err, proto.CodeNotReady) {
		t.Fatalf("err = %v", err)
	}
	if _, err := c2.StoreInstalls(ctx); !proto.IsCode(err, proto.CodeNotReady) {
		t.Fatalf("store.installs before ready: %v", err)
	}
	if _, err := c2.DeviceState(ctx); err != nil {
		t.Fatalf("device.state waited: %v", err)
	}
}

func TestNotificationsOfAnotherUser(t *testing.T) {
	t.Parallel()
	s := New(Default())
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s.PostNotification(proto.Notification{Key: "0|n", Package: "app.example", Clearable: true})
	s.PostNotification(proto.Notification{Key: "10|n", User: 10, Package: "app.example", Clearable: true})
	s.PostNotification(proto.Notification{Key: "10|m", User: 10, Package: "app.example", Clearable: true})
	if err := c.NotificationsDismiss(ctx, proto.NotificationDismiss{Key: "10|n"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("a copy's notification without its user: %v", err)
	}
	removed := c.Subscribe(4, proto.EventNotificationRemoved)
	if err := c.NotificationsOpen(ctx, proto.NotificationKey{Key: "10|n", User: 10}); err != nil {
		t.Fatal(err)
	}
	if r, err := proto.DecodeEvent[proto.NotificationRemoved](<-removed.C); err != nil || r.User != 10 || r.Key != "10|n" {
		t.Fatalf("%+v %v", r, err)
	}
	if err := c.NotificationsDismiss(ctx, proto.NotificationDismiss{All: true, User: 10}); err != nil {
		t.Fatal(err)
	}
	if l := s.State().Notifications; len(l) != 1 || l[0].User != 0 {
		t.Fatalf("left: %+v", l)
	}
}
