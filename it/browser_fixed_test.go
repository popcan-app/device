//go:build it && linux

package it

import (
	"net/url"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestTheBrowserKeepsToTheGivenDNS(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 10*time.Minute)
	resetNet(t)
	s := &seen{names: map[string][]string{}}
	serveDNSUDP(t, dnsListener, answerListener, "listener", s)
	serveDNSTCP(t, dnsListener, answerListener, "listener", s)
	if _, err := dev.NetDnsSet(ctx, proto.NetDNSSet{Port: proto.Some(dnsListener)}); err != nil {
		t.Fatalf("net.dns.set: %v", err)
	}
	clone := cloneProfile(t, "it-browser-dns", true)
	for _, pkg := range []string{chromePkg, probePkg} {
		if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: pkg, User: clone}); err != nil {
			t.Fatalf("profiles.install %s: %v", pkg, err)
		}
	}
	for _, user := range []int{0, clone} {
		open := func(tag string) bool {
			name := fresh(tag)
			r, err := dev.DisplayLaunch(ctx, proto.DisplayLaunch{Package: chromePkg, User: user, Action: "android.nfc.action.NDEF_DISCOVERED", URI: "http://" + name + "/"})
			if err != nil || r.User != user {
				t.Fatalf("user %d: display.launch: %+v %v", user, r, err)
			}
			for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
				if s.has("listener", name) {
					return true
				}
			}
			t.Logf("user %d: %s opened in %s", user, name, r.Component)
			return false
		}
		if !open("plain-") {
			t.Fatalf("user %d: Chromium didn't ask the given DNS even before", user)
		}
		time.Sleep(12 * time.Second)
		byHand(t, "own-dns", user)
		time.Sleep(4 * time.Second)
		if !open("asked-") {
			t.Errorf("user %d: with an encrypted DNS in its settings Chromium goes past the given one", user)
		}
		page := fresh("webview-")
		launchIn(t, user, url.Values{"web": {"http://" + page + "/"}})
		eventually(t, 40*time.Second, "a page in a WebView asks the given DNS", func() bool { return s.has("listener", page) })
	}
}

func TestTheBrowsersFixedSettings(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	web := serveWeb(t)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: chromePkg}) })
	enter := func(address string) {
		t.Helper()
		if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + "/before"}); err != nil {
			t.Fatalf("browser.open: %v", err)
		}
		waitPage(t, 0, "/before")
		bar := proto.Selector{ID: chromePkg + ":id/url_bar"}
		if _, err := dev.UiAct(ctx, proto.UIAct{Selector: bar, TimeoutMs: 20000}); err != nil {
			t.Fatalf("the address bar: %v", err)
		}
		eventually(t, 20*time.Second, "the address bar takes "+address, func() bool {
			if s, err := dev.ImeState(ctx); err != nil || !s.Active {
				return false
			}
			if _, err := dev.UiAct(ctx, proto.UIAct{Selector: bar, Action: "setText", Value: address}); err != nil {
				return false
			}
			time.Sleep(time.Second)
			r, err := dev.UiFind(ctx, proto.UIFind{Selector: bar})
			return err == nil && len(r.Matches) > 0 && r.Matches[0].Text == address
		})
		if _, err := dev.InputKey(ctx, proto.Key{Code: 66}); err != nil {
			t.Fatalf("input.key: %v", err)
		}
	}
	shows := func(text string) bool {
		zero := 0
		tree, err := dev.UiTree(ctx, proto.UITree{Display: &zero})
		if err != nil {
			return false
		}
		for _, w := range tree.Windows {
			if w.Package == chromePkg && holdsText(w.Nodes, text) {
				return true
			}
		}
		return false
	}
	enter("chrome://policy")
	for _, name := range []string{"DnsOverHttpsMode", "BrowserSignin", "GeminiSettings", "URLBlocklist"} {
		eventually(t, 30*time.Second, name+" on chrome://policy", func() bool { return shows(name) })
	}
	for _, address := range []string{"chrome://policy/test", "about:policy/test", "chrome://policy/test/?x"} {
		enter(address)
		eventually(t, 30*time.Second, address+" is blocked", func() bool { return shows("This page is blocked") })
		if shows("Apply policies") {
			t.Errorf("%s lets the fixed settings be replaced", address)
		}
	}
}
