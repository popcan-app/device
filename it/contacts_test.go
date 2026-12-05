//go:build it && linux

package it

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func probeLines(t *testing.T, since int64, prefix, last string, timeout time.Duration) map[string]string {
	t.Helper()
	probeLog(t, since, func(s string) bool { return s == prefix+last }, timeout)
	r, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Package: probePkg, Tag: "PopcanProbe", Since: since, Max: 2000})
	if err != nil {
		t.Fatalf("logs.read: %v", err)
	}
	out := map[string]string{}
	for _, e := range r.Entries {
		rest, ok := strings.CutPrefix(e.Message, prefix)
		if !ok {
			continue
		}
		k, v, _ := strings.Cut(rest, " ")
		if k == "hit" {
			t.Errorf("probe wrote a hidden contact: %s", rest)
		}
		out[k] = v
	}
	return out
}

func visibility(t *testing.T, p proto.ContactsVisibility) proto.ContactsVisibilityRule {
	t.Helper()
	r, err := dev.ContactsVisibilitySet(ctxFor(t, 30*time.Second), p)
	if err != nil {
		t.Fatalf("contacts.visibility.set %+v: %v", p, err)
	}
	return r
}

func probeRule(t *testing.T, want func(proto.ContactsVisibilityRule) bool) proto.ContactsVisibilityRule {
	t.Helper()
	ctx := ctxFor(t, 30*time.Second)
	var last proto.ContactsVisibilityRule
	for {
		l, err := dev.ContactsVisibilityList(ctx)
		if err == nil && l.Ready {
			for _, r := range l.Apps {
				if r.Package == probePkg {
					last = r
					if want(r) {
						return r
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("probe's rule stayed %+v", last)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func n(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func TestContactsGuard(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	if _, err := dev.ContactsReset(ctx); err != nil {
		t.Fatalf("contacts.reset: %v", err)
	}
	people := []proto.Contact{
		{ID: "c1", Version: "1", Name: &proto.ContactName{Display: "Ada Lovelace", Given: "Ada", Family: "Lovelace"},
			Phones: []proto.ContactPhone{{Number: "+1 555 0101", Type: "mobile"}}, Groups: []string{"Family"}},
		{ID: "c2", Version: "1", Name: &proto.ContactName{Display: "Bob Hidden", Given: "Bob", Family: "Hidden"},
			Phones: []proto.ContactPhone{{Number: "+1 555 0102", Type: "mobile"}}, Groups: []string{"Work"}},
		{ID: "c3", Version: "1", Name: &proto.ContactName{Display: "Carol Hidden", Given: "Carol", Family: "Hidden"},
			Phones: []proto.ContactPhone{{Number: "+1 555 0103", Type: "mobile"}}, Groups: []string{"Work"}},
	}
	if _, err := dev.ContactsPush(ctx, proto.ContactsPush{Contacts: people}); err != nil {
		t.Fatalf("contacts.push: %v", err)
	}
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.ContactsVisibilitySet(ctx, proto.ContactsVisibility{Package: probePkg, Mode: proto.VisibilityAll})
		_, _ = dev.ContactsReset(ctx)
	})
	visibility(t, proto.ContactsVisibility{Package: probePkg, Mode: proto.VisibilitySome, Contacts: []string{"c1"}})
	probeRule(t, func(r proto.ContactsVisibilityRule) bool { return n(r.Visible) == 1 && n(r.Created) == 0 })

	since := time.Now().UnixMilli() - 1000
	probe(t, 0, url.Values{"contacts": {"Hidden"}, "number": {"+1 555 0102"}})
	reads := probeLines(t, since, "PROBE contacts ", "done", time.Minute)
	for _, k := range []string{"contacts", "raw", "data", "entities", "filter", "suggest", "phonelookup", "groups", "appsearch", "multivcard"} {
		v, ok := reads[k]
		if !ok || strings.Contains(v, "Hidden") || strings.Contains(v, "0102") || strings.Contains(v, "0103") ||
			(k != "contacts" && k != "raw" && k != "data" && k != "entities" && k != "multivcard" && !strings.HasPrefix(v, "n=0")) {
			t.Errorf("contacts %s: %q", k, v)
		}
	}

	since = time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"cw": {"1"}, "max": {"40"}, "hidden": {"Bob Hidden"}, "hphone": {"+1 555 0102"},
		"label": {"Work"}, "name": {"Probe Made"}})
	w := probeLines(t, since, "PROBE cw "+id+" ", "done", 3*time.Minute)
	t.Logf("probe writes: %v", w)
	if e, ok := w["error"]; ok {
		t.Fatalf("probe: %s", e)
	}
	for k, want := range map[string]string{
		"visible": "raws=1 contacts=1 data=",
		"hidden":  "hits=0",
		"batch":   "hidden=0 mine=1",
		"asserts": "hits=0",
		"groups":  "n=0 summary=0 memberships=0 bygroup=0 exceptions=0 ungrouped=0",
		"calllog": "name=null",
	} {
		if !strings.HasPrefix(w[k], want) {
			t.Errorf("cw %s: %q, want %q", k, w[k], want)
		}
	}
	if !strings.HasSuffix(w["selection"], "rawdelete=0 contactupdate=0 dataupdate=0 datadelete=0") {
		t.Errorf("cw selection: %q", w["selection"])
	}
	if c := w["created"]; !strings.Contains(c, " visible=2 phone=true starred=1 ") || !strings.HasSuffix(c, " mode=2") {
		t.Errorf("cw created: %q", c)
	}

	l, err := dev.ContactsList(ctx, proto.Page{Limit: 100})
	if err != nil {
		t.Fatalf("contacts.list: %v", err)
	}
	byID := map[string]proto.Contact{}
	var made []string
	for _, e := range l.Contacts {
		if e.ID != "" {
			byID[e.ID] = e.Contact
		} else if e.Contact.Name != nil {
			made = append(made, e.Contact.Name.Display)
		}
	}
	for _, p := range people[1:] {
		got, ok := byID[p.ID]
		if !ok || got.Starred || len(got.Phones) != 1 || got.Phones[0].Number != p.Phones[0].Number || !slices.Equal(got.Groups, p.Groups) {
			t.Errorf("hidden %s changed: %+v", p.ID, got)
		}
	}
	if !byID["c1"].Starred {
		t.Errorf("visible c1 not starred by the probe: %+v", byID["c1"])
	}
	if !slices.Contains(made, "Probe Made Synced") {
		t.Errorf("contacts.list lacks the probe's synced contact: %v", made)
	}

	r := probeRule(t, func(r proto.ContactsVisibilityRule) bool { return n(r.Created) == 2 })
	if n(r.Visible) != 3 {
		t.Errorf("visible %d with two created, want 3", n(r.Visible))
	}
	pulled, err := dev.ContactsPull(ctx, proto.Pull{Limit: 100})
	if err != nil {
		t.Fatalf("contacts.pull: %v", err)
	}
	found := false
	for _, c := range pulled.Changes {
		if c.Contact != nil && c.Contact.Name != nil && c.Contact.Name.Display == "Probe Made Synced" {
			found = slices.Contains(c.CreatedBy, probePkg)
		}
		if c.ID != "" && len(c.CreatedBy) > 0 {
			t.Errorf("acked contact %s has createdBy %v", c.ID, c.CreatedBy)
		}
	}
	if !found {
		t.Errorf("contacts.pull: no change created by the probe in %+v", pulled.Changes)
	}

	visibility(t, proto.ContactsVisibility{Package: probePkg, Mode: proto.VisibilitySome, Contacts: []string{"c1"}, ForgetCreated: true})
	probeRule(t, func(r proto.ContactsVisibilityRule) bool { return n(r.Created) == 0 && n(r.Visible) == 1 })
}
