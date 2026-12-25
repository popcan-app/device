//go:build it && linux

package it

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestAWaitSeesWhatAnAppDrewWithoutAnEvent(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	view := proto.Selector{Desc: "Silent view", Package: probePkg}
	text := proto.Selector{Text: "Came silently", Package: probePkg}
	for name, see := range map[string]func() error{
		"ui.wait": func() error {
			_, err := dev.UiWait(ctx, proto.UIWait{Selector: text, TimeoutMs: 9000})
			return err
		},
		"ui.tree": func() error {
			for end := time.Now().Add(9 * time.Second); ; time.Sleep(100 * time.Millisecond) {
				r, err := dev.UiTree(ctx, proto.UITree{})
				if err != nil {
					return err
				}
				for _, w := range r.Windows {
					if findNode(w.Nodes, func(n proto.Node) bool { return n.Text == text.Text }) != nil {
						return nil
					}
				}
				if time.Now().After(end) {
					return errors.New("not in the tree")
				}
			}
		},
		"ui.act": func() error {
			_, err := dev.UiAct(ctx, proto.UIAct{Selector: text, Action: "tap", TimeoutMs: 9000})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			probe(t, 0, url.Values{"silent": {"4000"}})
			if _, err := dev.UiWait(ctx, proto.UIWait{Selector: view, TimeoutMs: 10000}); err != nil {
				t.Fatalf("the view: %v", err)
			}
			if err := see(); err != nil {
				t.Fatalf("the text the app drew later: %v; %s", err, windows(t))
			}
		})
	}
}
