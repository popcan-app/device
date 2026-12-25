//go:build it && linux

package it

import (
	"bytes"
	"image/color"
	"image/png"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func keepFromAgents(t *testing.T, packages ...string) {
	t.Helper()
	if packages == nil {
		packages = []string{}
	}
	if _, err := dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{ExcludePackages: &packages}); err != nil {
		t.Fatal(err)
	}
}

func excluded(t *testing.T, what string, err error) {
	t.Helper()
	if !proto.IsCode(err, proto.CodeExcluded) {
		t.Errorf("%s: %v, want excluded", what, err)
	}
}

func TestAnAppIsKeptFromAgents(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 6*time.Minute)
	agent := proto.AsAgent(owner)
	web, _ := serveLinks(t)
	d, err := dev.DisplayCreate(owner, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_ = dev.DisplayRemove(ctx, proto.DisplayRef{ID: d.ID})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &[]string{}})
	})
	if _, err := dev.BrowserOpen(owner, proto.BrowserOpen{Display: d.ID, URL: web + "/moving"}); err != nil {
		t.Fatal(err)
	}
	waitPage(t, d.ID, "/moving")
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"row": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE row "+id+" shown" }, 30*time.Second)
	zero := 0
	item := proto.Selector{Name: "Item 0", Exact: true, Display: &zero}
	found, err := dev.UiWait(agent, proto.UIWait{Selector: item, TimeoutMs: 10000})
	if err != nil || found.Match == nil {
		t.Fatalf("before the list: %v", err)
	}
	n := *found.Match

	keepFromAgents(t, probePkg)
	calls := map[string]func() error{
		"ui.tree":            func() error { _, err := dev.UiTree(agent, proto.UITree{Display: &zero}); return err },
		"ui.tree everywhere": func() error { _, err := dev.UiTree(agent, proto.UITree{}); return err },
		"ui.find":            func() error { _, err := dev.UiFind(agent, proto.UIFind{Selector: item}); return err },
		"ui.wait":            func() error { _, err := dev.UiWait(agent, proto.UIWait{Selector: item}); return err },
		"ui.scrollTo":        func() error { _, err := dev.UiScrollTo(agent, proto.UIScrollTo{Selector: item}); return err },
		"ui.act":             func() error { _, err := dev.UiAct(agent, proto.UIAct{Selector: item, Action: "tap"}); return err },
		"ui.act by ref":      func() error { _, err := dev.UiAct(agent, proto.UIAct{Ref: n.Ref, Action: "tap"}); return err },
		"ui.act by nodeId":   func() error { _, err := dev.UiAct(agent, proto.UIAct{NodeID: n.NodeID, Action: "tap"}); return err },
		"ui.capture":         func() error { _, err := dev.UiCapture(agent, proto.UICapture{Ref: n.Ref}); return err },
		"ui.global":          func() error { _, err := dev.UiGlobal(agent, proto.UIGlobal{Action: "back"}); return err },
		"input.tap":          func() error { _, err := dev.InputTap(agent, proto.Tap{X: 100, Y: 300}); return err },
		"input.swipe": func() error {
			_, err := dev.InputSwipe(agent, proto.Swipe{X1: 100, Y1: 900, X2: 100, Y2: 300, Ms: 100})
			return err
		},
		"input.key":          func() error { _, err := dev.InputKey(agent, proto.Key{Code: 4}); return err },
		"ime.commit":         func() error { return dev.ImeCommit(agent, proto.ImeText{Text: "x"}) },
		"display.screenshot": func() error { _, err := dev.DisplayScreenshot(agent, proto.Screenshot{ID: 0}); return err },
		"display.launch": func() error {
			_, err := dev.DisplayLaunch(agent, proto.DisplayLaunch{Display: d.ID, Package: probePkg})
			return err
		},
		"display.launch by link": func() error {
			_, err := dev.DisplayLaunch(agent, proto.DisplayLaunch{Display: d.ID, URI: "popcanprobe://run?id=x"})
			return err
		},
		"apps.stop": func() error { _, err := dev.AppsStop(agent, proto.PackageRef{Package: probePkg}); return err },
		"logs.read": func() error { _, err := dev.LogsRead(agent, proto.LogFilter{Package: probePkg}); return err },
		"files.list": func() error {
			_, err := dev.FilesList(agent, proto.FilesList{Path: "/Android/./media/" + probePkg})
			return err
		},
		"appdata.databases": func() error { _, err := dev.AppdataDatabases(agent, proto.PackageRef{Package: probePkg}); return err },
	}
	for name, call := range calls {
		excluded(t, name, call())
	}
	if _, err := dev.UiAct(agent, proto.UIAct{NodeID: n.NodeID, Action: "tap", Selector: proto.Selector{Display: &d.ID}}); !proto.IsCode(err, proto.CodeExcluded) && !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("ui.act by nodeId, naming another display: %v", err)
	}
	if _, err := dev.A11ySet(agent, proto.A11yConfig{ExcludePackages: &[]string{}}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("an agent changing the list: %v", err)
	}
	uid, err := uidOf(owner, probePkg)
	if err != nil {
		t.Fatal(err)
	}
	for who, ctx := range map[string]struct {
		some bool
		logs proto.LogFilter
	}{"owner": {true, proto.LogFilter{Since: since, Max: 2000}}, "agent": {false, proto.LogFilter{Since: since, Max: 2000}}} {
		call := owner
		if who == "agent" {
			call = agent
		}
		l, err := dev.LogsRead(call, ctx.logs)
		if err != nil {
			t.Fatal(err)
		}
		some := false
		for _, e := range l.Entries {
			some = some || int(e.UID) == uid
		}
		if some != ctx.some {
			t.Errorf("logs of the app for the %s: %v, want %v", who, some, ctx.some)
		}
	}

	if _, err := dev.UiTree(agent, proto.UITree{Display: &d.ID}); err != nil {
		t.Errorf("another display: %v", err)
	}
	if _, err := dev.DisplayScreenshot(agent, proto.Screenshot{ID: d.ID}); err != nil {
		t.Errorf("a picture of another display: %v", err)
	}
	_, err = dev.UiFind(owner, proto.UIFind{Selector: item})
	excluded(t, "ui.find of the owner", err)
	asked := dev.Subscribe(4, proto.EventAutofillGet)
	defer asked.Close()
	go func() {
		for e := range asked.C {
			if g, err := proto.DecodeEvent[proto.AutofillGet](e); err == nil {
				_, _ = dev.AutofillRespond(owner, proto.AutofillResponse{RequestID: g.RequestID, Username: "popcan"})
			}
		}
	}()
	_, err = dev.AutofillFill(owner, proto.AutofillFill{EntryID: "it"})
	excluded(t, "autofill.fill of the owner", err)
	if _, err := dev.DisplayScreenshot(owner, proto.Screenshot{ID: 0}); err != nil {
		t.Errorf("the owner's picture: %v", err)
	}

	keepFromAgents(t)
	if r, err := dev.AutofillFill(owner, proto.AutofillFill{EntryID: "it"}); err != nil || !r.Filled {
		t.Errorf("autofill.fill once the app may be read: %+v, %v", r, err)
	}

	keepFromAgents(t, probePkg, chromiumPkg)
	if _, err := dev.WebPages(owner, proto.WebPagesRequest{}); err != nil {
		t.Fatal(err)
	}
	page := waitPage(t, d.ID, "/moving")
	if ps, err := dev.WebPages(agent, proto.WebPagesRequest{}); err != nil || len(ps.Pages) != 0 {
		t.Errorf("pages of a kept browser: %d, %v", len(ps.Pages), err)
	}
	_, err = dev.WebText(agent, proto.WebSnapshotRequest{Page: page.Page})
	excluded(t, "web.text", err)
	_, err = dev.BrowserOpen(agent, proto.BrowserOpen{Display: d.ID, URL: web + "/moving"})
	excluded(t, "browser.open", err)

	keepFromAgents(t)
	if r, err := dev.UiWait(agent, proto.UIWait{Selector: item, TimeoutMs: 10000}); err != nil || r.Match == nil {
		t.Errorf("after the list: %v", err)
	}
}

func magenta(t *testing.T, raw []byte) int {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA); c.R > 240 && c.G < 15 && c.B > 240 {
				n++
			}
		}
	}
	return n
}

func TestSensitiveFieldsAreWithheldFromAgents(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 4*time.Minute)
	agent := proto.AsAgent(owner)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"sensitive": {""}})
	probeLog(t, since, func(s string) bool { return s == "PROBE sensitive "+id+" shown" }, 30*time.Second)
	time.Sleep(time.Second)
	zero := 0
	texts := func(who string, compact bool) (string, *proto.Node) {
		t.Helper()
		ctx := owner
		if who == "agent" {
			ctx = agent
		}
		r, err := dev.UiTree(ctx, proto.UITree{Display: &zero, Compact: compact})
		if err != nil {
			t.Fatal(err)
		}
		var all strings.Builder
		var field *proto.Node
		for _, w := range r.Windows {
			findNode(w.Nodes, func(n proto.Node) bool {
				all.WriteString(strings.Join([]string{n.Name, n.Text, n.Desc, n.Hint}, "|") + "\n")
				if n.Sensitive && n.Editable {
					field = &n
				}
				return false
			})
		}
		return all.String(), field
	}
	if all, field := texts("owner", false); !strings.Contains(all, "Marked text") || !strings.Contains(all, "Marked value") || field == nil {
		t.Fatalf("the owner doesn't see the marked fields (field found: %v)", field != nil)
	}
	var field *proto.Node
	for _, compact := range []bool{false, true} {
		var all string
		if all, field = texts("agent", compact); strings.Contains(all, "Marked") || !strings.Contains(all, "Plain text") {
			t.Errorf("compact %v: an agent sees marked content or lacks the rest", compact)
		}
	}
	if field == nil {
		t.Fatal("an agent isn't told that there is a field")
	}
	for name, sel := range map[string]proto.Selector{
		"text": {Text: "Marked value", Display: &zero}, "name": {Name: "Marked", Display: &zero}, "desc": {Desc: "Marked box", Display: &zero},
	} {
		if r, err := dev.UiFind(agent, proto.UIFind{Selector: sel}); err != nil || len(r.Matches) != 0 {
			t.Errorf("found by %s: %d, %v", name, len(r.Matches), err)
		}
		if r, err := dev.UiFind(owner, proto.UIFind{Selector: sel}); err != nil || len(r.Matches) == 0 {
			t.Errorf("the owner finds nothing by %s: %v", name, err)
		}
	}
	boxes, err := dev.UiFind(agent, proto.UIFind{Selector: proto.Selector{Class: "android.widget.EditText", Display: &zero}})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range boxes.Matches {
		if n.Sensitive && (n.Text != "" || n.Name != "" || n.Hint != "") {
			t.Error("ui.find gives an agent the content of a marked field")
		}
	}
	if _, err := dev.UiAct(agent, proto.UIAct{Ref: field.Ref, Action: "copy", Selector: proto.Selector{Display: &zero}}); !proto.IsCode(err, proto.CodeRejected) {
		t.Errorf("copy: %v", err)
	}
	for _, m := range []func() error{
		func() error { _, err := dev.UiViews(agent); return err },
		func() error { _, err := dev.ImeText(agent, proto.ImeTextRequest{}); return err },
		func() error { _, err := dev.UiSubscribe(agent, proto.UISubscribe{}); return err },
	} {
		if err := m(); !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("a method not for agents: %v", err)
		}
	}
	began := time.Now()
	mine, err := dev.DisplayScreenshot(owner, proto.Screenshot{ID: 0})
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(began)
	began = time.Now()
	theirs, err := dev.DisplayScreenshot(agent, proto.Screenshot{ID: 0, MaxSide: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("a picture took %v for the owner, %v for an agent", took, time.Since(began))
	if magenta(t, mine.PNG) == 0 {
		t.Error("the owner's picture lacks the marked text")
	}
	if n := magenta(t, theirs.PNG); n != 0 {
		t.Errorf("%d pixels of the marked text in an agent's picture", n)
	}
	if c, err := dev.UiCapture(agent, proto.UICapture{Ref: field.Ref, Pad: 300}); err != nil || magenta(t, c.PNG) != 0 {
		t.Errorf("ui.capture around it: %v", err)
	}
	if _, err := dev.UiAct(agent, proto.UIAct{Ref: field.Ref, Action: "setText", Value: "typed"}); err != nil {
		t.Errorf("filling it in: %v", err)
	}
	if all, _ := texts("owner", false); !strings.Contains(all, "typed") {
		t.Error("the text did not arrive")
	}
}

func TestAppsWithThePlatformsKeyOrUserAreRefused(t *testing.T) {
	phase(t, "")
	for _, f := range []string{"fixture-platform-key.apk", "fixture-platform-uid.apk"} {
		_, err := install(ctxFor(t, time.Minute), filepath.Join(assets, "fixtures", f), "it-"+strings.TrimSuffix(f, ".apk"), false)
		if err == nil || !strings.HasSuffix(err.Error(), ": "+proto.CodeBlocked) {
			t.Errorf("%s: %v", f, err)
		}
	}
	if l, err := dev.PackagesList(ctxFor(t, time.Minute), proto.PackagesList{}); err != nil {
		t.Fatal(err)
	} else {
		for _, p := range l.Packages {
			if p.Package == fixturePkg+".platform" {
				t.Error("installed all the same")
			}
		}
	}
}
