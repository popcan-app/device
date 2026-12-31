//go:build it && linux

package it

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func offerSave(t *testing.T, sub *proto.Subscription, entries ...proto.AutofillEntry) proto.AutofillQuery {
	t.Helper()
	q, ok := nextEvent[proto.AutofillQuery](t, sub, proto.EventAutofillQuery, 20*time.Second)
	if !ok {
		t.Fatal("no autofill.query for the form")
	}
	if _, err := dev.AutofillOffer(ctxFor(t, time.Minute), proto.AutofillOffer{RequestID: q.RequestID, Entries: append([]proto.AutofillEntry{}, entries...), Save: true}); err != nil {
		t.Fatalf("autofill.offer: %v", err)
	}
	return q
}

func typeInto(t *testing.T, field, text string) {
	t.Helper()
	editable := true
	if _, err := dev.UiAct(ctxFor(t, time.Minute), proto.UIAct{Selector: proto.Selector{Name: field, Editable: &editable, Package: probePkg}, Action: "setText", Value: text, TimeoutMs: 15000}); err != nil {
		t.Fatalf("typing into %s: %v; %s", field, err, windows(t))
	}
}

func press(t *testing.T, pkg, text string) {
	t.Helper()
	if _, err := dev.UiAct(ctxFor(t, time.Minute), proto.UIAct{Selector: proto.Selector{Text: text, Exact: pkg == "android", Package: pkg}, Action: "click", TimeoutMs: 15000}); err != nil {
		t.Fatalf("pressing %s: %v; %s", text, err, windows(t))
	}
}

func closeAndSave(t *testing.T) {
	t.Helper()
	sheet := proto.Selector{Text: "Save", Exact: true, Package: "android"}
	for range 3 {
		if _, err := dev.UiGlobal(ctxFor(t, time.Minute), proto.UIGlobal{Action: "back"}); err != nil {
			t.Fatalf("back: %v", err)
		}
		if _, err := dev.UiWait(ctxFor(t, time.Minute), proto.UIWait{Selector: sheet, TimeoutMs: 4000}); err == nil {
			break
		}
	}
	press(t, "android", "Save")
}

func leave(t *testing.T) {
	t.Helper()
	if _, err := dev.UiGlobal(ctxFor(t, time.Minute), proto.UIGlobal{Action: "home"}); err != nil {
		t.Fatalf("home: %v", err)
	}
	if _, err := dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
}

func takeSaved(t *testing.T, sub *proto.Subscription, user int, want proto.AutofillTyped) {
	t.Helper()
	s, ok := nextEvent[proto.AutofillSave](t, sub, proto.EventAutofillSave, 20*time.Second)
	if !ok || s.User != user || s.Package != probePkg || len(s.Signers) == 0 || s.WebDomain != "" {
		t.Fatalf("autofill.save: %+v, %t", s, ok)
	}
	got, err := dev.AutofillTake(ctxFor(t, time.Minute), proto.RequestRef{RequestID: s.RequestID})
	if err != nil || got != want {
		t.Fatalf("autofill.take gives another login than the one typed, name %q, %v", got.Username, err)
	}
	if _, err := dev.AutofillTake(ctxFor(t, time.Minute), proto.RequestRef{RequestID: s.RequestID}); !proto.IsCode(err, proto.CodeNothingPending) {
		t.Fatalf("the login is given a second time: %v", err)
	}
	if _, err := dev.AutofillRespond(ctxFor(t, time.Minute), proto.AutofillResponse{RequestID: s.RequestID}); err != nil {
		t.Fatalf("autofill.respond: %v", err)
	}
}

func TestSaveATypedLogin(t *testing.T) {
	phase(t, "")
	needLogins(t)
	clone := loginProfile(ctxFor(t, 5*time.Minute), t, "it-save")
	for name, user := range map[string]int{"main": 0, "clone": clone} {
		t.Run(name, func(t *testing.T) {
			sub := dev.Subscribe(64, "autofill.*")
			defer sub.Close()
			launchIn(t, user, url.Values{"login": {"one-time-code"}})
			offerSave(t, sub)
			typeInto(t, "user", secretUser)
			typeInto(t, "password", secretPass)
			typeInto(t, "code", secretCode)
			closeAndSave(t)
			takeSaved(t, sub, user, proto.AutofillTyped{Username: secretUser, Password: secretPass})
		})
	}
}

func TestSaveALoginOverTwoScreens(t *testing.T) {
	phase(t, "")
	needLogins(t)
	sub := dev.Subscribe(64, "autofill.*")
	defer sub.Close()
	launchIn(t, 0, url.Values{"steps": {"1"}})
	offerSave(t, sub)
	typeInto(t, "user", secretUser)
	press(t, probePkg, "Next step")
	offerSave(t, sub)
	typeInto(t, "password", secretPass)
	closeAndSave(t)
	takeSaved(t, sub, 0, proto.AutofillTyped{Username: secretUser, Password: secretPass})
}

func TestALoginThatIsNotKeptIsSaid(t *testing.T) {
	phase(t, "")
	needLogins(t)
	clone := loginProfile(ctxFor(t, 5*time.Minute), t, "it-dropped")
	for name, user := range map[string]int{"main": 0, "clone": clone} {
		t.Run(name, func(t *testing.T) {
			sub := dev.Subscribe(64, "autofill.*")
			defer sub.Close()
			since := time.Now().UnixMilli()
			launchIn(t, user, url.Values{"login": {"one-time-code"}})
			offerSave(t, sub)
			typeInto(t, "password", secretCode)
			closeAndSave(t)
			if s, ok := nextEvent[proto.AutofillSave](t, sub, proto.EventAutofillSave, 5*time.Second); ok {
				t.Fatalf("a code without a name is offered as a login: %+v", s)
			}
			r, err := dev.LogsRead(ctxFor(t, time.Minute), proto.LogFilter{Tags: []string{"Popcan"}, Since: since, Max: 1000})
			if err != nil {
				t.Fatalf("logs.read: %v", err)
			}
			said := false
			for _, e := range r.Entries {
				said = said || strings.Contains(e.Message, "autofill save: nothing to keep")
			}
			if !said {
				t.Fatal("the phone does not say that nothing was saved")
			}
		})
	}
}

func TestNoSaveWithoutTheServer(t *testing.T) {
	phase(t, "")
	needLogins(t)
	sub := dev.Subscribe(64, "autofill.*")
	defer sub.Close()
	launchIn(t, 0, url.Values{"login": {"one-time-code"}})
	q, ok := nextEvent[proto.AutofillQuery](t, sub, proto.EventAutofillQuery, 20*time.Second)
	if !ok {
		t.Fatal("no autofill.query for the form")
	}
	if _, err := dev.AutofillOffer(ctxFor(t, time.Minute), proto.AutofillOffer{RequestID: q.RequestID, Entries: []proto.AutofillEntry{}}); err != nil {
		t.Fatalf("autofill.offer: %v", err)
	}
	typeInto(t, "user", secretUser)
	typeInto(t, "password", secretPass)
	leave(t)
	if s, ok := nextEvent[proto.AutofillSave](t, sub, proto.EventAutofillSave, 5*time.Second); ok {
		t.Fatalf("a login is offered to a server that keeps none: %+v", s)
	}
	if _, err := dev.UiWait(ctxFor(t, time.Minute), proto.UIWait{Selector: proto.Selector{Text: "Save", Exact: true, Package: "android"}, TimeoutMs: 1000}); err == nil {
		t.Fatal("the phone asks whether to save it")
	}
}

func TestPasswordsOfTheCredentialManager(t *testing.T) {
	phase(t, "")
	needLogins(t)
	clone := loginProfile(ctxFor(t, 5*time.Minute), t, "it-passwords")
	for name, user := range map[string]int{"main": 0, "clone": clone} {
		t.Run(name, func(t *testing.T) {
			sub := dev.Subscribe(64, "autofill.*")
			defer sub.Close()
			since := time.Now().UnixMilli()
			launchIn(t, user, url.Values{"password": {"get"}})
			q := offerSave(t, sub, proto.AutofillEntry{ID: "e1", Label: "Trial Shop", Username: secretUser})
			if q.User != user || q.Package != probePkg {
				t.Fatalf("autofill.query: %+v", q)
			}
			g := confirmed[proto.AutofillGet](t, sub, proto.EventAutofillGet)
			if g.RequestID != q.RequestID || g.EntryID != "e1" {
				t.Fatalf("autofill.get: %+v", g)
			}
			if _, err := dev.AutofillRespond(ctxFor(t, time.Minute), proto.AutofillResponse{RequestID: g.RequestID, Username: secretUser, Password: secretPass}); err != nil {
				t.Fatalf("autofill.respond: %v", err)
			}
			if d, ok := nextEvent[proto.AutofillDone](t, sub, proto.EventAutofillDone, 20*time.Second); !ok || !d.Filled {
				t.Fatalf("autofill.done: %+v, %t", d, ok)
			}
			probeLogged(t, since, "password got "+secretUser+"|"+secretPass)

			since = time.Now().UnixMilli()
			launchIn(t, user, url.Values{"password": {"get"}})
			offerSave(t, sub, proto.AutofillEntry{ID: "e2", Label: "Trial Shop"})
			g = confirmed[proto.AutofillGet](t, sub, proto.EventAutofillGet)
			if _, err := dev.AutofillRespond(ctxFor(t, time.Minute), proto.AutofillResponse{RequestID: g.RequestID, Password: secretPass}); err != nil {
				t.Fatalf("autofill.respond: %v", err)
			}
			probeLogged(t, since, "password got |"+secretPass)

			since = time.Now().UnixMilli()
			launchIn(t, user, url.Values{"password": {"create"}})
			offerSave(t, sub)
			s := confirmed[proto.AutofillSave](t, sub, proto.EventAutofillSave)
			got, err := dev.AutofillTake(ctxFor(t, time.Minute), proto.RequestRef{RequestID: s.RequestID})
			if err != nil || got.Username != "ada" || got.Password != "typed-in-the-probe" || s.User != user {
				t.Fatalf("autofill.take: name %q for user %d, %v", got.Username, s.User, err)
			}
			if _, err := dev.AutofillRespond(ctxFor(t, time.Minute), proto.AutofillResponse{RequestID: s.RequestID}); err != nil {
				t.Fatalf("autofill.respond: %v", err)
			}
			probeLogged(t, since, "password created")
		})
	}
}
