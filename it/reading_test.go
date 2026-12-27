//go:build it && linux

package it

import (
	"context"
	"flag"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func setReading(t *testing.T, mode string) {
	t.Helper()
	ctx := ctxFor(t, time.Minute)
	st, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: mode})
	for err == nil && st.Service != (mode == proto.ReadingVisible) {
		select {
		case <-ctx.Done():
			t.Fatalf("reading %s: the service is connected: %v", mode, st.Service)
		case <-time.After(200 * time.Millisecond):
			st, err = dev.A11yState(ctx)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
}

func noticed(t *testing.T) (reader, listed string) {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"reader": {""}})
	said := func(what string) string {
		prefix := "PROBE " + what + " " + id + " "
		line := probeLog(t, since, func(s string) bool { return s == prefix+"true" || s == prefix+"false" }, 30*time.Second)
		return line[len(prefix):]
	}
	return said("reader"), said("listed")
}

func TestReadingPositions(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	owner := ctxFor(t, 6*time.Minute)
	agent := proto.AsAgent(owner)
	zero := 0
	t.Cleanup(func() {
		_, _ = dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{Mode: proto.ReadingHidden})
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
	})

	setReading(t, proto.ReadingOff)
	if reader, listed := noticed(t); reader != "false" || listed != "false" {
		t.Errorf("off: an app sees reader %s, listed %s", reader, listed)
	}
	for name, call := range map[string]func(context.Context) error{
		"ui.tree":  func(ctx context.Context) error { _, err := dev.UiTree(ctx, proto.UITree{Display: &zero}); return err },
		"ui.watch": func(ctx context.Context) error { _, err := dev.UiWatch(ctx, proto.UIWatch{}); return err },
		"ui.capture": func(ctx context.Context) error {
			_, err := dev.UiCapture(ctx, proto.UICapture{Ref: "w1:0"})
			return err
		},
	} {
		for who, ctx := range map[string]context.Context{"owner": owner, "agent": agent} {
			if err := call(ctx); !proto.IsCode(err, proto.CodeReadingOff) {
				t.Errorf("%s of the %s with reading off: %v", name, who, err)
			}
		}
	}
	if _, err := dev.WebPages(agent, proto.WebPagesRequest{}); !proto.IsCode(err, proto.CodeReadingOff) {
		t.Errorf("web.pages of an agent with reading off: %v", err)
	}
	if _, err := dev.DisplayScreenshot(agent, proto.Screenshot{ID: 0}); err != nil {
		t.Errorf("a picture with reading off: %v", err)
	}
	keepFromAgents(t, probePkg)
	_, err := dev.DisplayScreenshot(agent, proto.Screenshot{ID: 0})
	excluded(t, "a picture of a kept app with reading off", err)
	keepFromAgents(t)
	if reader, _ := noticed(t); reader != "false" {
		t.Error("off: a call connected the reader")
	}

	setReading(t, proto.ReadingHidden)
	if _, err := dev.UiTree(agent, proto.UITree{Display: &zero}); err != nil {
		t.Fatal(err)
	}
	if reader, listed := noticed(t); reader != "true" || listed != "false" {
		t.Errorf("hidden, after a read: an app sees reader %s, listed %s", reader, listed)
	}

	setReading(t, proto.ReadingVisible)
	if reader, listed := noticed(t); reader != "true" || listed != "true" {
		t.Errorf("visible: an app sees reader %s, listed %s", reader, listed)
	}
	setReading(t, proto.ReadingOff)
	reader, listed := noticed(t)
	for told := time.Now().Add(5 * time.Second); reader != "false" && time.Now().Before(told); reader, _ = noticed(t) {
		time.Sleep(200 * time.Millisecond)
	}
	if reader != "false" || listed != "false" {
		t.Errorf("off again: an app sees reader %s, listed %s", reader, listed)
	}
}

// Opens every app the owner installed on the phone under each position and logs what is left of it.
func TestInstalledAppsUnderEachPosition(t *testing.T) {
	phase(t, "")
	if !strings.Contains(flag.Lookup("test.run").Value.String(), t.Name()) {
		t.Skip("a measurement: runs only when asked for by name (IT_RUN)")
	}
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	apps, err := dev.AppsList(ctxFor(t, time.Minute), proto.AppsList{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range apps.Apps {
		if !a.System && a.Package != probePkg && len(names) < 20 {
			names = append(names, a.Package)
		}
	}
	if len(names) == 0 {
		t.Skip("no app of the owner on this phone")
	}
	t.Cleanup(func() { _, _ = dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{Mode: proto.ReadingHidden}) })
	zero := 0
	for _, mode := range []string{proto.ReadingOff, proto.ReadingHidden, proto.ReadingVisible} {
		setReading(t, mode)
		for _, pkg := range names {
			ctx := ctxFor(t, time.Minute)
			_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: pkg})
			if mode == proto.ReadingHidden {
				_, _ = dev.UiTree(ctx, proto.UITree{Display: &zero})
			}
			if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: pkg}); err != nil {
				t.Logf("%s %s: did not start: %v", mode, pkg, err)
				continue
			}
			time.Sleep(10 * time.Second)
			running, nodes := false, 0
			if l, err := dev.AppsList(ctx, proto.AppsList{}); err == nil {
				for _, a := range l.Apps {
					running = running || a.Package == pkg && a.Running
				}
			}
			began := time.Now()
			if mode != proto.ReadingOff {
				if r, err := dev.UiTree(ctx, proto.UITree{Display: &zero}); err == nil {
					for _, w := range r.Windows {
						if w.Package == pkg {
							findNode(w.Nodes, func(proto.Node) bool { nodes++; return false })
						}
					}
				}
			}
			t.Logf("%s %s: running %v, %d elements read in %v", mode, pkg, running, nodes, time.Since(began).Round(time.Millisecond))
			_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: pkg})
		}
	}
}
