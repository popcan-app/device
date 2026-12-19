package prototest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestA11y(t *testing.T) {
	s := New(Default())
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	snaps := c.Subscribe(1, proto.EventUISnapshot)
	sub, err := c.UiSubscribe(ctx, proto.UISubscribe{Display: 0, ThrottleMs: 50})
	if err != nil || !slices.Equal(sub.Displays, []int{0}) || sub.ThrottleMs != 100 {
		t.Fatalf("%+v %v", sub, err)
	}
	snap, err := proto.DecodeEvent[proto.UISnapshot](<-snaps.C)
	if err != nil || len(snap.Nodes) != 3 || snap.Nodes[0].NodeID != "w1:1" || !slices.Equal(snap.Nodes[0].ChildIDs, []string{"w1:2", "w1:3"}) ||
		snap.Nodes[1].Parent != "w1:1" || snap.Nodes[1].Ref != "" || len(snap.Windows) != 1 || snap.Windows[0].Nodes != nil {
		t.Fatalf("%+v %v", snap, err)
	}
	if r, err := c.UiAct(ctx, proto.UIAct{NodeID: "w1:3"}); err != nil || r.Ref != "w1:0.1" || r.NodeID != "w1:3" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := c.UiAct(ctx, proto.UIAct{NodeID: "w1:9"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("err = %v", err)
	}
	if g, err := c.UiGlobal(ctx, proto.UIGlobal{Action: "back"}); err != nil || g.Via != "key" {
		t.Fatalf("%+v %v", g, err)
	}
	if _, err := c.UiGlobal(ctx, proto.UIGlobal{Action: "fly"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("err = %v", err)
	}
	if st, err := c.A11yState(ctx); err != nil || st.Mode != "off" || st.Bridge || st.Reason != "off" {
		t.Fatalf("%+v %v", st, err)
	}
	changed := c.Subscribe(1, proto.EventA11yChanged)
	if st, err := c.A11ySet(ctx, proto.A11yConfig{Mode: "device"}); err != nil || !st.Bridge || !st.Service {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := proto.DecodeEvent[proto.A11yMode](<-changed.C); err != nil || st.Mode != "device" {
		t.Fatalf("%+v %v", st, err)
	}
	if g, err := c.UiGlobal(ctx, proto.UIGlobal{Action: "home"}); err != nil || g.Via != "accessibility" {
		t.Fatalf("%+v %v", g, err)
	}
	if st, err := c.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &[]string{"app.example"}}); err != nil || st.Bridge || st.Reason != "excluded" || st.Package != "app.example" {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := c.A11ySet(ctx, proto.A11yConfig{Mode: "apps", Packages: &[]string{"app.example"}, ExcludePackages: &[]string{}}); err != nil || !st.Bridge {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := c.A11ySet(ctx, proto.A11yConfig{Mode: "on"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("err = %v", err)
	}
	off := false
	if sub, err := c.UiSubscribe(ctx, proto.UISubscribe{Display: 0, On: &off}); err != nil || len(sub.Displays) != 0 {
		t.Fatalf("%+v %v", sub, err)
	}
}
