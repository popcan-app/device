//go:build it && linux

package it

import (
	"context"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func bridgeNode(ctx context.Context, t *testing.T, sub *proto.Subscription, match func(proto.Node) bool) proto.Node {
	t.Helper()
	nodes := map[string]proto.Node{}
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no matching node in the bridge")
		case e, ok := <-sub.C:
			if !ok {
				t.Fatal("events closed")
			}
			switch e.Name {
			case proto.EventUISnapshot:
				s, err := proto.DecodeEvent[proto.UISnapshot](e)
				if err != nil || s.Display != 0 {
					continue
				}
				nodes = map[string]proto.Node{}
				for _, n := range s.Nodes {
					nodes[n.NodeID] = n
				}
			case proto.EventUIDelta:
				d, err := proto.DecodeEvent[proto.UIDelta](e)
				if err != nil || d.Display != 0 {
					continue
				}
				for _, id := range d.Removed {
					delete(nodes, id)
				}
				for _, n := range append(d.Added, d.Changed...) {
					nodes[n.NodeID] = n
				}
			}
			for _, n := range nodes {
				if n.NodeID == "" || n.Ref != "" {
					t.Fatalf("stream node %+v", n)
				}
				if match(n) {
					return n
				}
			}
		}
	}
}

func TestUIBridge(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureUIBridge, proto.FeatureA11yMode); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 3*time.Minute)
	sub := dev.Subscribe(256, "ui.*")
	defer sub.Close()
	off := false
	t.Cleanup(func() {
		_, _ = dev.UiSubscribe(ctxFor(t, 30*time.Second), proto.UISubscribe{Display: 0, On: &off})
		_, _ = dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{Mode: proto.ReadingHidden, ExcludePackages: &[]string{}})
	})
	if _, err := dev.UiSubscribe(ctx, proto.UISubscribe{Display: 0}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	box := bridgeNode(ctx, t, sub, func(n proto.Node) bool { return n.Role == "textbox" && n.Name == "Message" && n.Package == probePkg })
	if box.Display == nil || *box.Display != 0 || box.WindowID == nil || box.InputType == "" {
		t.Fatalf("textbox %+v", box)
	}
	if r, err := dev.UiAct(ctx, proto.UIAct{NodeID: box.NodeID, Action: "setText", Value: "popcan bridge"}); err != nil || r.NodeID != box.NodeID {
		t.Fatalf("ui.act by nodeId: %+v %v", r, err)
	}
	bridgeNode(ctx, t, sub, func(n proto.Node) bool { return n.NodeID == box.NodeID && n.Text == "popcan bridge" })

	changed := dev.Subscribe(16, proto.EventA11yChanged)
	defer changed.Close()
	st, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingVisible, ExcludePackages: &[]string{}})
	if err != nil || st.Mode != proto.ReadingVisible || !st.Bridge {
		t.Fatalf("a11y.set visible: %+v %v", st, err)
	}
	for !st.Service {
		select {
		case <-ctx.Done():
			t.Fatal("the accessibility service never connected")
		case e := <-changed.C:
			st, _ = proto.DecodeEvent[proto.A11yMode](e)
		}
	}
	if g, err := dev.UiGlobal(ctx, proto.UIGlobal{Action: "back"}); err != nil || g.Via != "accessibility" {
		t.Fatalf("ui.global back: %+v %v", g, err)
	}
	if st, err = dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &[]string{probePkg}}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	for st.Reason != "excluded" || st.Service {
		select {
		case <-ctx.Done():
			t.Fatalf("the service stayed on in front of an excluded app: %+v", st)
		case e := <-changed.C:
			st, _ = proto.DecodeEvent[proto.A11yMode](e)
		}
	}
	if st, err = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden, ExcludePackages: &[]string{}}); err != nil || st.Bridge {
		t.Fatalf("a11y.set hidden: %+v %v", st, err)
	}
	if g, err := dev.UiGlobal(ctx, proto.UIGlobal{Action: "home"}); err != nil || g.Via != "key" {
		t.Fatalf("ui.global home: %+v %v", g, err)
	}
}
