//go:build it && linux

package it

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const (
	loginRP      = "popcan.example"
	selectorPkg  = "com.android.credentialmanager"
	keptProfile  = "it-logins-kept"
	fakeB64      = "cG9wY2Fu"
	secretUser   = "carol"
	secretPass   = "it-password"
	secretCode   = "850453"
	secretNoCode = secretUser + "|" + secretPass + "|"
	secretFilled = secretNoCode + secretCode
)

func needLogins(t *testing.T) {
	t.Helper()
	if err := dev.Hello().Require(proto.FeatureAutofill, proto.FeatureProfileLogins); err != nil {
		t.Fatal(err)
	}
}

func launchIn(t *testing.T, user int, params url.Values) string {
	t.Helper()
	id := "l" + strconv.FormatInt(time.Now().UnixNano(), 36)
	params.Set("id", id)
	if _, err := dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg, User: user}); err != nil {
		t.Fatalf("apps.stop: %v", err)
	}
	if _, err := dev.DisplayLaunch(ctxFor(t, time.Minute), proto.DisplayLaunch{Package: probePkg, User: user, URI: "popcanprobe://run?" + params.Encode()}); err != nil {
		t.Fatalf("display.launch for user %d: %v", user, err)
	}
	return id
}

func nextEvent[T any](t *testing.T, sub *proto.Subscription, name string, within time.Duration) (T, bool) {
	t.Helper()
	var none T
	deadline := time.After(within)
	for {
		select {
		case <-deadline:
			return none, false
		case e, ok := <-sub.C:
			if !ok {
				t.Fatal("events closed")
			}
			if e.Name != name {
				continue
			}
			v, err := proto.DecodeEvent[T](e)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return v, true
		}
	}
}

func fillLogin(t *testing.T, user int, hint, focus, filled string) string {
	t.Helper()
	ctx := ctxFor(t, 2*time.Minute)
	sub := dev.Subscribe(64, "autofill.*")
	defer sub.Close()
	since := time.Now().UnixMilli() - 1000
	var id string
	var q proto.AutofillQuery
	var ok bool
	for range 3 {
		id = launchIn(t, user, url.Values{"login": {hint}, "focus": {focus}})
		if q, ok = nextEvent[proto.AutofillQuery](t, sub, proto.EventAutofillQuery, 10*time.Second); ok {
			break
		}
		t.Logf("user %d: no autofill.query, the form is opened again", user)
	}
	if !ok {
		t.Fatalf("user %d: no autofill.query for the form", user)
	}
	if q.User != user || q.Package != probePkg || len(q.Signers) == 0 {
		t.Fatalf("autofill.query names user %d, package %q and %d signers, want user %d", q.User, q.Package, len(q.Signers), user)
	}
	if _, err := dev.AutofillOffer(ctx, proto.AutofillOffer{RequestID: q.RequestID, Entries: []proto.AutofillEntry{
		{ID: "erin", Label: "Trial Shop", Username: "erin"}, {ID: secretUser, Label: "Trial Shop", Username: secretUser},
	}}); err != nil {
		t.Fatalf("autofill.offer: %v", err)
	}
	for _, name := range []string{"erin", secretUser} {
		if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: name}, TimeoutMs: 15000}); err != nil {
			t.Fatalf("user %d: the sheet does not name %s: %v", user, name, err)
		}
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{Text: secretUser}, Action: "click"}); err != nil {
		t.Fatalf("picking the login: %v", err)
	}
	g, ok := nextEvent[proto.AutofillGet](t, sub, proto.EventAutofillGet, 20*time.Second)
	if !ok || g.EntryID != secretUser {
		t.Fatalf("autofill.get for %q, %t", g.EntryID, ok)
	}
	if g.RequestID != q.RequestID {
		t.Fatalf("autofill.get for request %q, want %q", g.RequestID, q.RequestID)
	}
	if _, err := dev.AutofillRespond(ctx, proto.AutofillResponse{RequestID: g.RequestID, Username: secretUser, Password: secretPass, OTP: secretCode}); err != nil {
		t.Fatalf("autofill.respond: %v", err)
	}
	if d, ok := nextEvent[proto.AutofillDone](t, sub, proto.EventAutofillDone, 20*time.Second); !ok || d != (proto.AutofillDone{RequestID: q.RequestID, EntryID: secretUser, Filled: true}) {
		t.Fatalf("autofill.done: %+v, %t", d, ok)
	}
	probeLogged(t, since, "login "+id+" "+filled)
	return id
}

func TestAutofillForm(t *testing.T) {
	phase(t, "")
	needLogins(t)
	for _, hint := range []string{"2faAppOTPCode", "emailOTPCode", "smsOTPCode", "one-time-code"} {
		for _, focus := range []string{"user", "code"} {
			t.Run(hint+" "+focus, func(t *testing.T) { fillLogin(t, 0, hint, focus, secretFilled) })
		}
	}
	t.Run("a form without hints", func(t *testing.T) { fillLogin(t, 0, "", "user", secretFilled) })
	t.Run("a field for something else", func(t *testing.T) {
		since := time.Now().UnixMilli() - 1000
		id := fillLogin(t, 0, "postalCode", "user", secretNoCode)
		time.Sleep(time.Second)
		r, err := dev.LogsRead(ctxFor(t, 10*time.Second), proto.LogFilter{Tag: "PopcanProbe", Since: since, Max: 1000})
		if err != nil {
			t.Fatalf("logs.read: %v", err)
		}
		for _, e := range r.Entries {
			if strings.HasPrefix(e.Message, "PROBE login "+id+" ") && !strings.HasSuffix(strings.TrimSpace(e.Message), "|") {
				t.Fatalf("the postal code was filled: %q", e.Message)
			}
		}
	})
}

func TestAutofillPlainPage(t *testing.T) {
	phase(t, "")
	needLogins(t)
	t.Cleanup(func() {
		_, _ = dev.A11ySet(ctxFor(t, time.Minute), proto.A11yConfig{Mode: proto.ReadingHidden})
	})
	page := `<meta name=viewport content=width=device-width><form><p><input type=text oninput=say()><p><input type=password oninput=say()></form>` +
		`<p id=o>got nothing</p><script>function say(){var f=document.forms[0];o.textContent='got '+f[0].value+' '+f[1].value.length}</script>`
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(page))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	site := "http://127.0.0.1:" + webPort + "/"
	for name, c := range map[string]struct {
		field  int
		action string
		secret proto.AutofillResponse
		says   string
		done   proto.AutofillDone
	}{
		"both fields":     {0, "click", proto.AutofillResponse{Username: secretUser, Password: secretPass}, fmt.Sprintf("got %s %d", secretUser, len(secretPass)), proto.AutofillDone{Filled: true}},
		"from the second": {1, "click", proto.AutofillResponse{Username: secretUser, Password: secretPass}, fmt.Sprintf("got %s %d", secretUser, len(secretPass)), proto.AutofillDone{Filled: true}},
		"with a finger":   {0, "tap", proto.AutofillResponse{Username: secretUser, Password: secretPass}, fmt.Sprintf("got %s %d", secretUser, len(secretPass)), proto.AutofillDone{Filled: true}},
		"no value for it": {0, "click", proto.AutofillResponse{OTP: secretCode}, "got nothing", proto.AutofillDone{Reason: "no_value"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := ctxFor(t, 2*time.Minute)
			sub := dev.Subscribe(64, "autofill.*")
			defer sub.Close()
			setReading(t, proto.ReadingOff)
			setReading(t, proto.ReadingHidden)
			launchIn(t, 0, url.Values{"web": {site}})
			if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: "got nothing"}, TimeoutMs: 20000}); err != nil {
				t.Fatalf("the page: %v", err)
			}
			editable := true
			pressed, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{Class: "android.widget.EditText", Editable: &editable, Index: &c.field}, Action: c.action})
			if err != nil {
				t.Fatalf("touching the field: %v", err)
			}
			t.Logf("pressed via %s", pressed.Via)
			q, ok := nextEvent[proto.AutofillQuery](t, sub, proto.EventAutofillQuery, 20*time.Second)
			if !ok || len(q.Fields) != 2 || q.Fields[0].Hint != "username" || q.Fields[1].Hint != "password" {
				t.Fatalf("autofill.query: %+v, %t", q.Fields, ok)
			}
			if _, err := dev.AutofillOffer(ctx, proto.AutofillOffer{RequestID: q.RequestID, Entries: []proto.AutofillEntry{{ID: "e1", Label: "Trial Shop", Username: "erin"}}}); err != nil {
				t.Fatalf("autofill.offer: %v", err)
			}
			if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: "erin"}, TimeoutMs: 15000}); err != nil {
				t.Fatalf("the sheet: %v", err)
			}
			if _, err := dev.UiAct(ctx, proto.UIAct{Selector: proto.Selector{Text: "erin"}, Action: "click"}); err != nil {
				t.Fatalf("picking the login: %v", err)
			}
			g, ok := nextEvent[proto.AutofillGet](t, sub, proto.EventAutofillGet, 20*time.Second)
			if !ok || g.RequestID != q.RequestID {
				t.Fatalf("autofill.get: %+v, %t", g, ok)
			}
			c.secret.RequestID, c.done.RequestID, c.done.EntryID = g.RequestID, g.RequestID, "e1"
			if _, err := dev.AutofillRespond(ctx, c.secret); err != nil {
				t.Fatalf("autofill.respond: %v", err)
			}
			if d, ok := nextEvent[proto.AutofillDone](t, sub, proto.EventAutofillDone, 20*time.Second); !ok || d != c.done {
				t.Fatalf("autofill.done: %+v, %t", d, ok)
			}
			if _, err := dev.UiWait(ctx, proto.UIWait{Selector: proto.Selector{Text: c.says}, TimeoutMs: 15000}); err != nil {
				t.Fatalf("the page does not say %q: %v", c.says, err)
			}
		})
	}
}

func loginProfile(ctx context.Context, t *testing.T, name string) int {
	t.Helper()
	user := cloneProfile(t, name, true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	return user
}

func TestProfileAutofill(t *testing.T) {
	phase(t, "")
	needLogins(t)
	ctx := ctxFor(t, 10*time.Minute)
	user := loginProfile(ctx, t, "it-autofill")
	fillLogin(t, user, "2faAppOTPCode", "user", secretFilled)
	fillLogin(t, 0, "2faAppOTPCode", "user", secretFilled)
	stopWithApp(ctx, t, user)
	if _, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{User: user}); err != nil {
		t.Fatalf("profiles.ensure: %v", err)
	}
	fillLogin(t, user, "2faAppOTPCode", "user", secretFilled)
}

func syncKeys(t *testing.T, keys ...proto.Passkey) {
	t.Helper()
	if _, err := dev.PasskeysSync(ctxFor(t, time.Minute), proto.Passkeys{Passkeys: append([]proto.Passkey{}, keys...)}); err != nil {
		t.Fatalf("passkeys.sync: %v", err)
	}
	t.Cleanup(func() {
		_, _ = dev.PasskeysSync(ctxFor(t, time.Minute), proto.Passkeys{Passkeys: []proto.Passkey{}})
	})
}

func key(id string, users ...int) proto.Passkey {
	return proto.Passkey{ID: id, RPID: loginRP, UserName: "ada", UserHandle: "dXNlci0x", Users: users}
}

func confirmed[T any](t *testing.T, sub *proto.Subscription, name string) T {
	t.Helper()
	var last error
	taps := 0
	for range 30 {
		_, last = dev.UiAct(ctxFor(t, 20*time.Second), proto.UIAct{Selector: proto.Selector{Text: "Continue", Exact: true, Package: selectorPkg}, Action: "click", TimeoutMs: 1000})
		if last == nil {
			taps++
		}
		if v, ok := nextEvent[T](t, sub, name, time.Second); ok {
			return v
		}
	}
	t.Fatalf("no %s after %d taps in the system's sheet: %v; %s", name, taps, last, windows(t))
	panic("unreachable")
}

func windows(t *testing.T) string {
	t.Helper()
	tree, err := dev.UiTree(ctxFor(t, 20*time.Second), proto.UITree{Compact: true})
	if err != nil {
		return "ui.tree: " + err.Error()
	}
	seen := []string{"windows"}
	for _, w := range tree.Windows {
		seen = append(seen, fmt.Sprintf("%s %q with %d nodes", w.Package, w.Title, countNodes(w.Nodes)))
	}
	return strings.Join(seen, ", ")
}

func countNodes(nodes []proto.Node) int {
	n := len(nodes)
	for _, x := range nodes {
		n += countNodes(x.Children)
	}
	return n
}

func probeLogged(t *testing.T, since int64, want string) {
	t.Helper()
	eventually(t, 30*time.Second, "the probe logs "+want, func() bool {
		r, err := dev.LogsRead(ctxFor(t, 10*time.Second), proto.LogFilter{Tag: "PopcanProbe", Since: since, Max: 1000})
		return err == nil && slices.ContainsFunc(r.Entries, func(e proto.LogEntry) bool { return strings.HasPrefix(e.Message, "PROBE "+want) })
	})
}

func signIn(t *testing.T, user int) {
	t.Helper()
	sub := dev.Subscribe(64, "passkey.*")
	defer sub.Close()
	since := time.Now().UnixMilli()
	launchIn(t, user, url.Values{"passkey": {"get"}, "rp": {loginRP}})
	g := confirmed[proto.PasskeyGet](t, sub, proto.EventPasskeyGet)
	if g.AndroidUser != user || g.Package != probePkg {
		t.Fatalf("passkey.get names user %d and package %q, want user %d", g.AndroidUser, g.Package, user)
	}
	if _, err := dev.PasskeyRespond(ctxFor(t, time.Minute), proto.PasskeyResponse{RequestID: g.RequestID, AuthenticatorData: fakeB64, Signature: fakeB64}); err != nil {
		t.Fatalf("passkey.respond: %v", err)
	}
	probeLogged(t, since, "passkey asserted")
}

func TestProfilePasskeys(t *testing.T) {
	phase(t, "")
	needLogins(t)
	ctx := ctxFor(t, 10*time.Minute)
	user := loginProfile(ctx, t, "it-passkeys")

	syncKeys(t, key("ZXZlcnl3aGVyZQ"))
	signIn(t, user)
	signIn(t, 0)

	syncKeys(t, key("Y2xvbmU", user))
	signIn(t, user)
	since := time.Now().UnixMilli()
	launchIn(t, 0, url.Values{"passkey": {"get"}, "rp": {loginRP}})
	probeLogged(t, since, "passkey get error android.credentials.GetCredentialException.TYPE_NO_CREDENTIAL")

	syncKeys(t)
	sub := dev.Subscribe(64, "passkey.*")
	defer sub.Close()
	since = time.Now().UnixMilli()
	launchIn(t, user, url.Values{"passkey": {"create"}, "rp": {loginRP}})
	c := confirmed[proto.PasskeyCreate](t, sub, proto.EventPasskeyCreate)
	if c.AndroidUser != user {
		t.Fatalf("passkey.create names user %d, want %d", c.AndroidUser, user)
	}
	if _, err := dev.PasskeyRespond(ctx, madeKey(c.RequestID)); err != nil {
		t.Fatalf("passkey.respond: %v", err)
	}
	probeLogged(t, since, "passkey created")
	if l, err := dev.PasskeysList(ctx); err != nil || len(l.Passkeys) != 1 || len(l.Passkeys[0].Users) != 1 || l.Passkeys[0].Users[0] != user {
		t.Fatalf("a passkey made in the profile is kept for it alone until the next sync: %+v %v", l, err)
	}
}

func madeKey(request string) proto.PasskeyResponse {
	return proto.PasskeyResponse{RequestID: request, CredentialID: "bWFkZQ", AttestationObject: fakeB64, AuthenticatorData: fakeB64, PublicKey: fakeB64, PublicKeyAlgorithm: -7}
}

func endsUnanswered(t *testing.T, sub *proto.Subscription, request string, within time.Duration) {
	t.Helper()
	r, ok := nextEvent[proto.RequestRef](t, sub, proto.EventPasskeyCancel, within)
	if !ok || r.RequestID != request {
		t.Fatalf("the question stays open: cancel for %q, %t", r.RequestID, ok)
	}
	if _, err := dev.PasskeyRespond(ctxFor(t, time.Minute), madeKey(request)); !proto.IsCode(err, proto.CodeNothingPending) {
		t.Fatalf("a late answer: %v", err)
	}
	if l, err := dev.PasskeysList(ctxFor(t, time.Minute)); err != nil || len(l.Passkeys) != 0 {
		t.Fatalf("a late answer left %d passkeys, %v", len(l.Passkeys), err)
	}
}

func TestPasskeyAskerEnds(t *testing.T) {
	phase(t, "")
	needLogins(t)
	ctx := ctxFor(t, 10*time.Minute)
	syncKeys(t)
	clone := loginProfile(ctx, t, "it-passkey-ends")
	sub := dev.Subscribe(64, "passkey.*")
	defer sub.Close()
	for _, user := range []int{0, clone} {
		launchIn(t, user, url.Values{"passkey": {"create"}, "rp": {loginRP}})
		c := confirmed[proto.PasskeyCreate](t, sub, proto.EventPasskeyCreate)
		if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg, User: user}); err != nil {
			t.Fatalf("apps.stop: %v", err)
		}
		endsUnanswered(t, sub, c.RequestID, 5*time.Second)
	}
}

func TestPasskeyTakenBack(t *testing.T) {
	phase(t, "")
	needLogins(t)
	syncKeys(t)
	sub := dev.Subscribe(64, "passkey.*")
	defer sub.Close()
	launchIn(t, 0, url.Values{"passkey": {"create"}, "rp": {loginRP}, "takeback": {"15000"}})
	c := confirmed[proto.PasskeyCreate](t, sub, proto.EventPasskeyCreate)
	endsUnanswered(t, sub, c.RequestID, 25*time.Second)
}

func TestStopLeavesAProfileWithLogins(t *testing.T) {
	phase(t, "stop")
	ctx := ctxFor(t, 5*time.Minute)
	p, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: keptProfile})
	if err != nil {
		t.Fatalf("profiles.ensure: %v", err)
	}
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: p.User}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
}

func TestRestartProfileLogins(t *testing.T) {
	phase(t, "restart")
	needLogins(t)
	user := cloneProfile(t, keptProfile, true)
	fillLogin(t, user, "2faAppOTPCode", "user", secretFilled)
	syncKeys(t, key("YWdhaW4"))
	signIn(t, user)
}
