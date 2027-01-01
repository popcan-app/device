package proto_test

import (
	"testing"

	"github.com/popcan-app/device/proto"
)

func TestAppsClose(t *testing.T) {
	st := appState()
	st.Profiles = []proto.Profile{{User: 0, Type: "owner"}, {User: 10, Type: "clone", Name: "Work"}}
	st.Packages[0].Users = []int{0, 10}
	st.Packages = append(st.Packages, proto.InstalledPackage{Package: "app.call"}, proto.InstalledPackage{Package: "org.chromium.chrome"})
	st.Tasks = []proto.Task{
		{TaskID: 1, Package: "app.example", Top: "app.example/.Main"},
		{TaskID: 2, Package: "app.example", User: 10, Top: "app.example/.Main"},
		{TaskID: 3, Display: 5, Package: "app.example", Top: "app.example/.Main"},
		{TaskID: 4, Package: "app.call", Top: "app.call/.Main"},
	}
	st.Kept = map[string]string{"app.call": proto.KeptCall}
	_, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeatureAppClose) {
		t.Fatal("no feature")
	}
	tasks := func() int {
		t.Helper()
		l, err := c.TasksList(x, proto.TasksList{})
		if err != nil {
			t.Fatal(err)
		}
		return len(l.Tasks)
	}
	if r, err := c.AppsClose(x, proto.AppClose{Package: "app.example", Watched: []int{0}}); err != nil || r.Closed || r.Tasks != 0 || r.Kept != proto.KeptFront || tasks() != 4 {
		t.Fatalf("in front where somebody looks: %+v %v", r, err)
	}
	if r, err := c.AppsClose(x, proto.AppClose{Package: "app.example", User: 10, Watched: []int{0}}); err != nil || !r.Closed || r.User != 10 || r.Tasks != 1 || r.Kept != "" || tasks() != 3 {
		t.Fatalf("the clone behind it: %+v %v", r, err)
	}
	if r, err := c.AppsClose(x, proto.AppClose{Package: "app.example"}); err != nil || !r.Closed || r.Tasks != 2 || tasks() != 1 {
		t.Fatalf("on both displays: %+v %v", r, err)
	}
	if r, err := c.AppsClose(x, proto.AppClose{Package: "app.example"}); err != nil || !r.Closed || r.Tasks != 0 {
		t.Fatalf("closed already: %+v %v", r, err)
	}
	if r, err := c.AppsClose(x, proto.AppClose{Package: "app.call"}); err != nil || r.Closed || r.Kept != proto.KeptCall || tasks() != 1 {
		t.Fatalf("in a call: %+v %v", r, err)
	}
	for _, bad := range []struct {
		p    proto.AppClose
		code string
	}{
		{proto.AppClose{}, proto.CodeBadParams},
		{proto.AppClose{Package: "app.example", Watched: []int{-1}}, proto.CodeBadParams},
		{proto.AppClose{Package: "app.none"}, proto.CodeNotFound},
		{proto.AppClose{Package: "app.call", User: 10}, proto.CodeNotFound},
		{proto.AppClose{Package: "org.chromium.chrome"}, proto.CodeRejected},
	} {
		if _, err := c.AppsClose(x, bad.p); !proto.IsCode(err, bad.code) {
			t.Errorf("%+v: %v, want %s", bad.p, err, bad.code)
		}
	}
}
