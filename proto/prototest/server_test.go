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
	s.Update(func(st *State) {
		st.Notifications = append(st.Notifications, proto.Notification{Key: "n1", Package: "app.example"})
	})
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
	if len(calls) != 3 || calls[2] != "ime.commit" {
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
}
