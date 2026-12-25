//go:build it && linux

package it

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func typingCalls(ctx context.Context) map[string]func() error {
	call := func(method string, params any) func() error {
		return func() error { return dev.Call(ctx, method, params, nil) }
	}
	return map[string]func() error{
		"ime.commit":        call("ime.commit", map[string]any{"text": "x"}),
		"ime.compose":       call("ime.compose", map[string]any{"text": "x"}),
		"ime.finishCompose": call("ime.finishCompose", nil),
		"ime.delete":        call("ime.delete", map[string]any{"before": 1}),
		"ime.select":        call("ime.select", map[string]any{"start": 0}),
		"ime.action":        call("ime.action", nil),
	}
}

func keysView(t *testing.T, display int) string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, display, url.Values{"keys": {""}})
	if line := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE keys "+id+" ") }, 30*time.Second); !strings.HasSuffix(line, " true") {
		t.Fatalf("the view has no focus: %s", line)
	}
	return id
}

func keysSeen(t *testing.T, since int64, id string) (n int) {
	t.Helper()
	r, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Tag: "PopcanProbe", Since: since, Max: 2000})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range r.Entries {
		if strings.HasPrefix(e.Message, "PROBE key "+id+" ") || strings.HasPrefix(e.Message, "PROBE text ") {
			n++
		}
	}
	return n
}

func typingCleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &[]string{}})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
	})
}

func TestAnAgentTypesOnlyIntoATextField(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 3*time.Minute)
	agent := proto.AsAgent(owner)
	typingCleanup(t)
	since := time.Now().UnixMilli()
	id := keysView(t, 0)
	for name, call := range typingCalls(agent) {
		if err := call(); !proto.IsCode(err, proto.CodeNoEditor) {
			t.Errorf("%s without a text field: %v, want no_editor", name, err)
		} else if e, ok := errors.AsType[*proto.Error](err); !ok || !strings.Contains(e.Message, "input.key") {
			t.Errorf("%s doesn't say how keys get there", name)
		}
	}
	time.Sleep(time.Second)
	if n := keysSeen(t, since, id); n != 0 {
		t.Errorf("%d keys arrived from refused calls", n)
	}
	if _, err := dev.InputKey(agent, proto.Key{Code: 52}); err != nil {
		t.Errorf("input.key: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE key "+id+" 52" }, 20*time.Second)
	if err := dev.ImeKey(agent, proto.ImeKey{Code: 53}); err != nil {
		t.Errorf("ime.key: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE key "+id+" 53" }, 20*time.Second)
	if err := dev.ImeCommit(owner, proto.ImeText{Text: "z"}); err != nil {
		t.Errorf("a letter of the owner: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE key "+id+" 54" }, 20*time.Second)

	imeEditor(t, owner)
	imeState(t, owner, func(s proto.ImeState) bool { return s.Active && s.Editor != nil && s.Editor.Package == probePkg })
	if err := dev.ImeCommit(agent, proto.ImeText{Text: "field"}); err != nil {
		t.Errorf("into a text field: %v", err)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE text ") && strings.Contains(s, "field") }, 20*time.Second)
}

func keptFromTyping(t *testing.T, agent context.Context, id string) {
	t.Helper()
	since := time.Now().UnixMilli()
	calls := typingCalls(agent)
	calls["ime.key"] = func() error { return dev.ImeKey(agent, proto.ImeKey{Code: 52}) }
	calls["ime.state"] = func() error { _, err := dev.ImeState(agent); return err }
	calls["ime.hide"] = func() error { return dev.ImeHide(agent) }
	for name, call := range calls {
		excluded(t, name, call())
	}
	time.Sleep(time.Second)
	if n := keysSeen(t, since, id); n != 0 {
		t.Errorf("%d keys arrived from refused calls", n)
	}
}

func TestAnAgentCannotTypeIntoAKeptApp(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 4*time.Minute)
	agent := proto.AsAgent(owner)
	typingCleanup(t)
	id := keysView(t, 0)
	keepFromAgents(t, probePkg)
	keptFromTyping(t, agent, id)
	for _, m := range []string{"autofill.offer", "autofill.respond", "passkey.respond"} {
		if err := dev.Call(agent, m, map[string]any{"requestId": "it"}, nil); !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("%s of an agent: %v", m, err)
		}
	}
	since := time.Now().UnixMilli()
	if err := dev.ImeCommit(owner, proto.ImeText{Text: "z"}); err != nil {
		t.Errorf("a letter of the owner: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE key "+id+" 54" }, 20*time.Second)
}

func TestAnAgentCannotTypeIntoAKeptAppOnAnotherDisplay(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 5*time.Minute)
	agent := proto.AsAgent(owner)
	d, err := dev.DisplayCreate(owner, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, time.Minute), proto.DisplayRef{ID: d.ID}) })
	typingCleanup(t)
	id := keysView(t, d.ID)
	if _, err := dev.InputTap(owner, proto.Tap{Display: d.ID, X: 360, Y: 1200}); err != nil {
		t.Fatal(err)
	}
	keepFromAgents(t, probePkg)
	keptFromTyping(t, agent, id)
}

func TestAnAgentTypesBesideAKeptApp(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 5*time.Minute)
	agent := proto.AsAgent(owner)
	web, _ := serveLinks(t)
	d, err := dev.DisplayCreate(owner, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 280})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, time.Minute), proto.DisplayRef{ID: d.ID}) })
	typingCleanup(t)
	if _, err := dev.BrowserOpen(owner, proto.BrowserOpen{Display: d.ID, URL: web + "/moving"}); err != nil {
		t.Fatal(err)
	}
	waitPage(t, d.ID, "/moving")
	since := time.Now().UnixMilli()
	imeEditor(t, owner)
	imeState(t, owner, func(s proto.ImeState) bool { return s.Active && s.Editor != nil && s.Editor.Package == probePkg })
	keepFromAgents(t, chromiumPkg)
	if err := dev.ImeCommit(agent, proto.ImeText{Text: "beside"}); err != nil {
		t.Errorf("text beside a kept app: %v", err)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE text ") && strings.Contains(s, "beside") }, 20*time.Second)
}

func TestAnAgentCannotTypeIntoAKeptClone(t *testing.T) {
	phase(t, "")
	owner := ctxFor(t, 6*time.Minute)
	agent := proto.AsAgent(owner)
	typingCleanup(t)
	user := cloneProfile(t, "it-typing", true)
	if _, err := dev.ProfilesInstall(owner, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatal(err)
	}
	params := url.Values{"keys": {""}}
	if line := probeIn(t, user, params, "keys"); !strings.HasSuffix(line, "true") {
		t.Fatalf("the view has no focus: %s", line)
	}
	keepFromAgents(t, probePkg)
	keptFromTyping(t, agent, params.Get("id"))
}
