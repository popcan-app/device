package proto_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

const notesPkg = "com.example.notes"

func storeState() prototest.State {
	st := prototest.Default()
	st.Services.Store = true
	st.Profiles = []proto.Profile{{User: 10, Type: "clone", Name: "Work"}}
	st.GoogleAccounts = []proto.GoogleAccount{{Email: "someone@example.com"}}
	st.Store.Auth.Mode = proto.StoreAnonymous
	st.Store.Apps = []proto.StoreApp{{Package: notesPkg, Name: "Notes", Free: true, Available: true, VersionCode: 12, VersionName: "1.2", CertSHA256: []string{strings.Repeat("ab", 32)}}}
	return st
}

func storeOutcome(t *testing.T, sub *proto.Subscription) any {
	t.Helper()
	for {
		select {
		case e := <-sub.C:
			v, err := e.Typed()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := v.(*proto.StoreProgress); !ok {
				return v
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no outcome")
		}
	}
}

func TestStoreIsRefusedWhileOff(t *testing.T) {
	st := storeState()
	st.Services.Store = false
	_, c := dial(t, st)
	x := ctx(t)
	for name, f := range map[string]func() error{
		"auth.status": func() error { _, err := c.StoreAuthStatus(x); return err },
		"auth.select": func() error {
			_, err := c.StoreAuthSelect(x, proto.StoreAuthSelect{Mode: proto.StoreAnonymous})
			return err
		},
		"search": func() error { _, err := c.StoreSearch(x, proto.StoreSearch{Query: "notes"}); return err },
		"details": func() error {
			_, err := c.StoreDetails(x, proto.StorePackages{Packages: []string{notesPkg}})
			return err
		},
		"reviews": func() error { _, err := c.StoreReviews(x, proto.StoreReviews{Package: notesPkg}); return err },
		"updates": func() error { _, err := c.StoreUpdates(x, proto.StorePackages{}); return err },
		"install": func() error {
			_, err := c.StoreInstall(x, proto.StoreInstall{Package: notesPkg, VersionCode: 12, Users: []int{0}})
			return err
		},
		"cancel":   func() error { _, err := c.StoreCancel(x, proto.StoreInstallRef{ID: "a"}); return err },
		"installs": func() error { _, err := c.StoreInstalls(x); return err },
	} {
		if err := f(); !proto.IsCode(err, proto.CodeRejected) {
			t.Errorf("store.%s while the store is off: %v", name, err)
		}
	}
}

func TestStoreLookups(t *testing.T) {
	_, c := dial(t, storeState())
	x := ctx(t)
	if f, err := c.StoreSearch(x, proto.StoreSearch{Query: "note"}); err != nil || len(f.Apps) != 1 || f.Apps[0].CertSHA256 != nil {
		t.Fatalf("search %+v %v", f, err)
	}
	if d, err := c.StoreDetails(x, proto.StorePackages{Packages: []string{notesPkg, "com.example.gone"}}); err != nil || len(d.Apps) != 1 || !slices.Equal(d.Missing, []string{"com.example.gone"}) {
		t.Fatalf("details %+v %v", d, err)
	}
	if _, err := c.StoreAuthSelect(x, proto.StoreAuthSelect{Mode: proto.StoreMicroG}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("microg while microG is off: %v", err)
	}
	if s, err := c.StoreAuthSelect(x, proto.StoreAuthSelect{Mode: proto.StoreNone}); err != nil || s.Action != "" || s.Status.Mode != proto.StoreNone {
		t.Fatalf("signing out %+v %v", s, err)
	}
	if _, err := c.StoreSearch(x, proto.StoreSearch{Query: "note"}); !proto.IsCode(err, proto.CodeModeRequired) {
		t.Fatalf("search without a mode: %v", err)
	}
}

func TestStorePage(t *testing.T) {
	st := storeState()
	count, ads := int64(1000000), false
	a := &st.Store.Apps[0]
	a.Downloads, a.DownloadCount, a.Ads, a.Stars = "1M", &count, &ads, []int64{1, 2, 3, 4, 5}
	a.DataSafety = &proto.StoreDataSafety{Shared: &proto.StoreData{Title: "No data shared", Items: []proto.StoreDataItem{}}}
	st.Store.Apps = append(st.Store.Apps, proto.StoreApp{Package: "com.example.other"})
	for i := range 21 {
		st.Store.Reviews = map[string][]proto.StoreReview{notesPkg: append(st.Store.Reviews[notesPkg], proto.StoreReview{Stars: 1 + i%5, Time: int64(i)})}
	}
	_, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeatureStorePage) {
		t.Fatal("no storePage feature")
	}
	d, err := c.StoreDetails(x, proto.StorePackages{Packages: []string{notesPkg}})
	if err != nil || d.Apps[0].Ads == nil || *d.Apps[0].Ads || len(d.Apps[0].Stars) != 5 || d.Apps[0].DataSafety.Shared.Items == nil || d.Apps[0].DataSafety.Collected != nil {
		t.Fatalf("details of one app %+v %v", d, err)
	}
	if d, err := c.StoreDetails(x, proto.StorePackages{Packages: []string{notesPkg, "com.example.other"}}); err != nil || d.Apps[0].Stars != nil || *d.Apps[0].DownloadCount != count || d.Apps[1].DownloadCount != nil {
		t.Fatalf("details of two apps %+v %v", d, err)
	}
	r, err := c.StoreReviews(x, proto.StoreReviews{Package: notesPkg, Sort: proto.ReviewsNewest})
	if err != nil || len(r.Reviews) != 20 || r.Reviews[0].Time != 20 || r.Next == "" {
		t.Fatalf("reviews %+v %v", r, err)
	}
	if r, err = c.StoreReviews(x, proto.StoreReviews{Package: notesPkg, Sort: proto.ReviewsNewest, Page: r.Next}); err != nil || len(r.Reviews) != 1 || r.Next != "" {
		t.Fatalf("the last page %+v %v", r, err)
	}
	if r, err := c.StoreReviews(x, proto.StoreReviews{Package: "com.example.gone"}); err != nil || len(r.Reviews) != 0 {
		t.Fatalf("an unknown app %+v %v", r, err)
	}
	if _, err := c.StoreReviews(x, proto.StoreReviews{Package: notesPkg, Sort: "best"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("an unknown sort: %v", err)
	}

	st.Hello.Features = slices.DeleteFunc(slices.Clone(st.Hello.Features), func(f string) bool { return f == proto.FeatureStorePage })
	_, c = dial(t, st)
	if _, err := c.StoreReviews(x, proto.StoreReviews{Package: notesPkg}); !proto.IsCode(err, proto.CodeUnsupported) {
		t.Fatalf("an older store: %v", err)
	}
	if d, err := c.StoreDetails(x, proto.StorePackages{Packages: []string{notesPkg}}); err != nil || d.Apps[0].Ads != nil || d.Apps[0].Downloads != "" {
		t.Fatalf("details of an older store %+v %v", d, err)
	}
}

func TestStoreSignIn(t *testing.T) {
	st := storeState()
	st.Services.MicroG = true
	st.Store.Action = proto.StoreActionConsent
	srv, c := dial(t, st)
	x := ctx(t)
	s, err := c.StoreAuthSelect(x, proto.StoreAuthSelect{Mode: proto.StoreMicroG, Display: 3})
	if err != nil || s.Action != proto.StoreActionConsent || s.Display == nil || *s.Display != 3 || s.Status.Mode != proto.StoreAnonymous {
		t.Fatalf("consent %+v %v", s, err)
	}
	srv.Update(func(st *prototest.State) { st.Store.Action = "" })
	if s, err := c.StoreAuthSelect(x, proto.StoreAuthSelect{Mode: proto.StoreMicroG}); err != nil || s.Action != "" || s.Status.Account != "someone@example.com" {
		t.Fatalf("after the consent %+v %v", s, err)
	}
}

func TestStoreInstall(t *testing.T) {
	srv, c := dial(t, storeState())
	x := ctx(t)
	sub := c.Subscribe(64, "store.*")
	defer sub.Close()
	install := func(p proto.StoreInstall) any {
		t.Helper()
		if _, err := c.StoreInstall(x, p); err != nil {
			t.Fatal(err)
		}
		return storeOutcome(t, sub)
	}
	if _, err := c.StoreInstall(x, proto.StoreInstall{Package: notesPkg, VersionCode: 12}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("no users for a new app: %v", err)
	}
	if _, err := c.StoreInstall(x, proto.StoreInstall{Package: notesPkg, VersionCode: 12, Users: []int{11}}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("an unknown profile: %v", err)
	}
	done, ok := install(proto.StoreInstall{ID: "a", Package: notesPkg, VersionCode: 12, Users: []int{10}}).(*proto.StoreInstalled)
	if !ok || done.ID != "a" || done.Previous != 0 || !slices.Equal(done.Users, []int{10}) {
		t.Fatalf("into a profile only: %+v", done)
	}
	has := func(p proto.PackagesList) []int {
		l, err := c.PackagesList(x, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range l.Packages {
			if i.Package == notesPkg {
				return append([]int{-1}, i.Users...)
			}
		}
		return nil
	}
	if a, b := has(proto.PackagesList{}), has(proto.PackagesList{AllUsers: true}); a != nil || !slices.Equal(b, []int{-1, 10}) {
		t.Fatalf("packages.list %v, with allUsers %v", a, b)
	}

	srv.Update(func(st *prototest.State) { st.Store.Apps[0].VersionCode = 13 })
	u, err := c.StoreUpdates(x, proto.StorePackages{Packages: []string{notesPkg}})
	if err != nil || len(u.Updates) != 1 || u.Updates[0].Installed.VersionCode != 12 || !u.Updates[0].SignerMatch || !slices.Equal(u.Updates[0].Users, []int{10}) {
		t.Fatalf("updates %+v %v", u, err)
	}
	if f, ok := install(proto.StoreInstall{Package: notesPkg, VersionCode: 12}).(*proto.StoreFailed); !ok || f.Code != proto.CodeOutdated {
		t.Fatalf("the old version %+v", f)
	}
	if f, ok := install(proto.StoreInstall{Package: notesPkg, VersionCode: 13, ExpectedSigners: []string{strings.Repeat("00", 32)}}).(*proto.StoreFailed); !ok || f.Code != proto.CodeSignature {
		t.Fatalf("another signer %+v", f)
	}
	if d, ok := install(proto.StoreInstall{Package: notesPkg, VersionCode: 13}).(*proto.StoreInstalled); !ok || d.Previous != 12 || !slices.Equal(d.Users, []int{10}) {
		t.Fatalf("an update in place %+v", d)
	}
	if d, ok := install(proto.StoreInstall{Package: notesPkg, VersionCode: 13, Users: []int{0}}).(*proto.StoreInstalled); !ok || d.Previous != 0 || !slices.Equal(d.Users, []int{0, 10}) {
		t.Fatalf("the same version for one more user %+v", d)
	}
	if r, err := c.PackagesUninstall(x, proto.Uninstall{Package: notesPkg, User: 10}); err != nil || r.User != 10 {
		t.Fatalf("uninstall from the profile %+v %v", r, err)
	}

	srv.Update(func(st *prototest.State) { st.Store.Hold = true })
	if _, err := c.StoreInstall(x, proto.StoreInstall{ID: "b", Package: notesPkg, VersionCode: 13, Users: []int{0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StoreInstall(x, proto.StoreInstall{Package: notesPkg, VersionCode: 13, Users: []int{0}}); !proto.IsCode(err, proto.CodeBusy) {
		t.Fatalf("the same app twice: %v", err)
	}
	if _, err := c.StoreCancel(x, proto.StoreInstallRef{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	if f, ok := storeOutcome(t, sub).(*proto.StoreFailed); !ok || f.ID != "b" || f.Code != proto.CodeCancelled {
		t.Fatalf("cancelled %+v", f)
	}
	if _, err := c.StoreCancel(x, proto.StoreInstallRef{ID: "b"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("cancelled twice: %v", err)
	}
	if l, err := c.StoreInstalls(x); err != nil || l.Installs[len(l.Installs)-1].Code != proto.CodeCancelled {
		t.Fatalf("installs %+v %v", l, err)
	}
}

func TestStoreSwitchedOffWhileInstalling(t *testing.T) {
	st := storeState()
	st.Store.Hold = true
	_, c := dial(t, st)
	x := ctx(t)
	sub := c.Subscribe(64, "store.*")
	defer sub.Close()
	if _, err := c.StoreInstall(x, proto.StoreInstall{ID: "a", Package: notesPkg, VersionCode: 12, Users: []int{0}}); err != nil {
		t.Fatal(err)
	}
	off, on := false, true
	if _, err := c.ServicesConfigure(x, proto.ServicesConfigure{Store: &off}); err != nil {
		t.Fatal(err)
	}
	if f, ok := storeOutcome(t, sub).(*proto.StoreFailed); !ok || f.ID != "a" || f.Code != proto.CodeRejected {
		t.Fatalf("switched off %+v", f)
	}
	if _, err := c.ServicesConfigure(x, proto.ServicesConfigure{Store: &on}); err != nil {
		t.Fatal(err)
	}
	if l, err := c.StoreInstalls(x); err != nil || len(l.Installs) != 1 || l.Installs[0].Code != proto.CodeRejected {
		t.Fatalf("installs %+v %v", l, err)
	}
}

func FuzzStoreReplies(f *testing.F) {
	for _, s := range []string{
		`{"mode":"microg","account":"a@example.com","accounts":["a@example.com"],"signIn":{"state":"failed","error":"network"}}`,
		`{"action":"consent","display":2,"status":{"mode":"none","accounts":[],"signIn":{"state":"idle"}}}`,
		`{"apps":[{"package":"com.example.notes","rating":4.5,"versionCode":12,"certSha256":["00"],"libraries":[{"package":"a.b","versionCode":1}]}],"next":"n","missing":["a.b"]}`,
		`{"apps":[{"package":"a.b","downloads":"1M","downloadCount":1000000,"ads":false,"stars":[1,2,3,4,5],"contact":{"email":"a@example.com"},"dataSafety":{"shared":{"items":[{"optional":true}]}}}]}`,
		`{"package":"a.b","reviews":[{"stars":4,"time":1700000000000,"reply":{"text":"x"}}],"next":"n"}`,
		`{"updates":[{"package":"a.b","versionCode":2,"installed":{"versionCode":1},"users":[0,10],"signerMatch":true}],"missing":[],"checked":1,"truncated":false}`,
		`{"installs":[{"id":"a","package":"a.b","versionCode":1,"users":[0],"stage":"downloading","bytes":1,"total":2}]}`,
		`{"id":"a","package":"a.b","versionCode":1,"code":"cancelled","message":"x","installed":true,"users":[0]}`,
		`{"versionCode":1e99}`, `null`, `[]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, v := range []any{new(proto.StoreAuth), new(proto.StoreAuthSelected), new(proto.StoreFound), new(proto.StoreDetails), new(proto.StoreReviewed), new(proto.StoreUpdates), new(proto.StoreInstalls)} {
			_ = json.Unmarshal(b, v)
		}
		for _, name := range []string{proto.EventStoreProgress, proto.EventStoreInstalled, proto.EventStoreFailed} {
			if v, err := (proto.Event{Name: name, Data: b}).Typed(); err == nil {
				if _, err := json.Marshal(v); err != nil {
					t.Fatalf("%s does not survive a round trip: %v", name, err)
				}
			}
		}
	})
}
