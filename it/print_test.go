//go:build it && linux

package it

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

const spoolerPkg = "com.android.printspooler"

// printed starts a print of the probe in the way named by how and returns how to wait for what it says of it.
func printed(t *testing.T, user int, how, name string) func(what string, within time.Duration) string {
	t.Helper()
	return printedBy(t, probePkg, user, how, name)
}

func printedBy(t *testing.T, pkg string, user int, how, name string) func(what string, within time.Duration) string {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := "p" + strconv.FormatInt(time.Now().UnixNano()+launches.Add(1), 36)
	uri := "popcanprobe://run?" + url.Values{"print": {how}, "name": {name}, "id": {id}}.Encode()
	if _, err := dev.DisplayLaunch(ctxFor(t, time.Minute), proto.DisplayLaunch{Package: pkg, User: user, URI: uri}); err != nil {
		t.Fatalf("display.launch: %v", err)
	}
	prefix := "PROBE print " + id + " "
	return func(what string, within time.Duration) string {
		t.Helper()
		var said []string
		ends := func(s string) bool {
			return s == "completed" || s == "failed" || s == "cancelled" || strings.HasPrefix(s, "stuck")
		}
		var got string
		eventually(t, within, "print "+how+" says "+what, func() bool {
			r, err := dev.LogsRead(ctxFor(t, 10*time.Second), proto.LogFilter{Tag: "PopcanProbe", Since: since, Max: 1000})
			if err != nil {
				return false
			}
			said = said[:0]
			for _, e := range r.Entries {
				if s, ok := strings.CutPrefix(e.Message, prefix); ok {
					said = append(said, s)
					if what == "end" && ends(s) || what != "end" && strings.HasPrefix(s, what) {
						got = s
						return true
					}
				}
			}
			return false
		})
		return got
	}
}

func needPrint(t *testing.T) {
	t.Helper()
	if err := dev.Hello().Require(proto.FeaturePrint); err != nil {
		t.Fatal(err)
	}
}

// browserPrints tells by the release of the browser in the image whether it is built with printing.
func browserPrints(t *testing.T) bool {
	t.Helper()
	release := os.Getenv("IT_BROWSER")
	var major, minor, patch int
	if _, err := fmt.Sscanf(release, "v%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("IT_BROWSER is the release of the browser in the image, not %q: %v", release, err)
	}
	return major > 1 || major == 1 && minor >= 2
}

func isPDF(t *testing.T, user int, path string) {
	t.Helper()
	r, err := dev.ReadFile(ctxFor(t, time.Minute), proto.FileRead{User: user, Path: path})
	if err != nil {
		t.Errorf("read %s: %v", path, err)
		return
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) || !bytes.Contains(b[max(0, len(b)-1024):], []byte("%%EOF")) {
		t.Errorf("%s is no PDF: %d bytes, %v", path, len(b), err)
	}
}

func downloads(t *testing.T, user int, with string) (names []string) {
	t.Helper()
	for offset := 0; ; {
		ls, err := dev.FilesList(ctxFor(t, time.Minute), proto.FilesList{User: user, Path: "/Download", Offset: offset, Limit: 5000})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ls.Entries {
			if strings.Contains(e.Name, with) {
				names = append(names, e.Name)
			}
		}
		offset += len(ls.Entries)
		if offset >= ls.Total || len(ls.Entries) == 0 {
			return names
		}
	}
}

func TestPrint(t *testing.T) {
	phase(t, "")
	needPrint(t)
	s := watchSaved(t)
	n := strings.TrimSuffix(fresh("Bill "), dnsSuffix)
	saved := func(name string, within time.Duration) proto.SavedFile {
		t.Helper()
		f := s.one(0, "/Download/"+name, within)
		if f.Package != probePkg || f.Kind != proto.SavedPrint || f.Type != "application/pdf" {
			t.Errorf("a print: %+v", f)
		}
		isPDF(t, 0, "/Download/"+name)
		return f
	}
	locale := func(tag string) {
		t.Helper()
		if _, err := dev.DeviceLocale(ctxFor(t, time.Minute), proto.Locales{Locales: tag}); err != nil {
			t.Fatalf("device.locale %s: %v", tag, err)
		}
	}
	st, err := dev.DeviceState(ctxFor(t, time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { locale(st.Locales) })
	locale("en-GB")
	for i, c := range []struct{ how, name, file, paper string }{
		{"view", n, n + ".pdf", "paper ISO_A4 8270x11690"},
		{"view", n + ".pdf", n + " (1).pdf", "paper ISO_A4"},
		{"web", n + " ../web\n", n + " .. web.pdf", ""},
		{"helper", n + " helper", n + " helper.pdf", ""},
		{"letter", n + " letter", n + " letter.pdf", "paper NA_LETTER"},
		{"landscape", n + " wide", n + " wide.pdf", "paper ISO_A4 11690x8270"},
		{"many", n + " many", n + " many.pdf", ""},
		{"us", n + " us", n + " us.pdf", "paper NA_LETTER"},
	} {
		removeSaved(t, 0, "/Download/"+c.file)
		if c.how == "us" {
			locale("en-US")
		}
		start := time.Now()
		says := printed(t, 0, c.how, c.name)
		if c.paper != "" {
			if got := says("paper", 30*time.Second); !strings.HasPrefix(got, c.paper) {
				t.Errorf("%s: %s, want %s", c.how, got, c.paper)
			}
		}
		got := says("end", time.Minute)
		if c.how == "web" && got == "failed" && !browserPrints(t) {
			t.Log("this WebView is built without printing: the app is told that the job failed")
			continue
		}
		if got != "completed" {
			t.Errorf("print %d, %s: %s", i, c.how, got)
			continue
		}
		t.Logf("%s: done after %v", c.how, time.Since(start).Round(100*time.Millisecond))
		says("finish", 10*time.Second)
		saved(c.file, 20*time.Second)
	}
}

func TestPrintThatFails(t *testing.T) {
	phase(t, "")
	needPrint(t)
	n := strings.TrimSuffix(fresh("fault "), dnsSuffix)
	for how, want := range map[string]string{
		"fail-layout": "failed", "fail-write": "failed", "rubbish": "failed", "empty": "failed", "cancel": "cancelled", "leave": "cancelled",
	} {
		if got := printed(t, 0, how, n+how)("end", time.Minute); got != want {
			t.Errorf("%s: %s, want %s", how, got, want)
		}
	}
	pids := func() []int {
		r, err := dev.AppsRunning(ctxFor(t, time.Minute), proto.AppsRunning{Package: probePkg})
		if err != nil {
			t.Fatalf("apps.running: %v", err)
		}
		var ids []int
		for _, p := range r.Processes {
			ids = append(ids, p.PID)
		}
		return ids
	}
	before := pids()
	if len(before) == 0 {
		t.Fatal("the probe doesn't run before it dies")
	}
	printed(t, 0, "die", n+"die")("paper", 30*time.Second)
	eventually(t, 30*time.Second, "the app dies", func() bool {
		return !slices.ContainsFunc(pids(), func(id int) bool { return slices.Contains(before, id) })
	})
	noSpooler(t)
	if left := downloads(t, 0, n); left != nil {
		t.Errorf("left in Download: %q", left)
	}
	removeSaved(t, 0, "/Download/"+n+"after.pdf")
	if got := printed(t, 0, "view", n+"after")("end", time.Minute); got != "completed" {
		t.Errorf("a print after the faults: %s", got)
	}
}

func TestPrintsOfOneAppWaitForEachOther(t *testing.T) {
	phase(t, "")
	needPrint(t)
	n := strings.TrimSuffix(fresh("turn "), dnsSuffix)
	twice := printed(t, 0, "twice", n+"twice")
	twice("1 completed", time.Minute)
	twice("2 completed", time.Minute)
	again := printed(t, 0, "again", n+"again")
	again("1 cancelled", 30*time.Second)
	if got := again("1 still writes", 10*time.Second); got != "1 still writes true" {
		t.Errorf("the cancelled job had ended its writing before the next one: %s", got)
	}
	again("2 completed", time.Minute)
	away := printed(t, 0, "away", n+"away")
	away("paper", 30*time.Second)
	time.Sleep(3 * time.Second)
	next := printed(t, 0, "exported", n+"next")
	if got := next("end", time.Minute); got != "completed" {
		t.Errorf("a print after the activity of one that still wrote was closed: %s", got)
	}
	away("ended its writing", time.Second)
	if left := downloads(t, 0, n); len(left) != 4 {
		t.Errorf("in Download: %q", left)
	}
	noSpooler(t)
}

func TestPrintOfAPageThatNobodyTouched(t *testing.T) {
	phase(t, "")
	needPrint(t)
	n := strings.TrimSuffix(fresh("page "), dnsSuffix)
	page := printed(t, 0, "browser", n)
	page("1 completed", time.Minute)
	page("2 failed", time.Minute)
	page("waits for a touch", 10*time.Second)
	if _, err := dev.InputTap(ctxFor(t, time.Minute), proto.Tap{X: 540, Y: 1200}); err != nil {
		t.Fatal(err)
	}
	page("3 completed", time.Minute)
	if left := downloads(t, 0, n); len(left) != 2 {
		t.Errorf("in Download: %q", left)
	}
}

func TestPrintOfAnAppThatHangs(t *testing.T) {
	phase(t, "")
	needPrint(t)
	const second = probePkg + ".second"
	ctx := ctxFor(t, 10*time.Minute)
	if _, err := install(ctx, filepath.Join(assets, "probe-second.apk"), "it-probe-second", true); err != nil {
		t.Fatalf("install the second probe: %v", err)
	}
	t.Cleanup(func() {
		if _, err := dev.PackagesUninstall(ctxFor(t, time.Minute), proto.Uninstall{Package: second}); err != nil {
			t.Errorf("uninstall the second probe: %v", err)
		}
	})
	n := strings.TrimSuffix(fresh("hang "), dnsSuffix)
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg}) })
	burst := printed(t, 0, "burst", n+"burst")
	burst("ended 1 failed", 30*time.Second)
	burst("paper", 30*time.Second)
	if got := printedBy(t, second, 0, "view", n+"beside")("end", 30*time.Second); got != "completed" {
		t.Errorf("a print of another app beside one that hangs: %s", got)
	}
	layout := printedBy(t, second, 0, "hang-layout", n+"layout")
	layout("paper", 30*time.Second)
	burst("ended 2 failed", 3*time.Minute)
	if got := layout("end", 3*time.Minute); got != "failed" {
		t.Errorf("hangs in its layout: %s", got)
	}
	if got := printedBy(t, second, 0, "view", n+"after")("end", 30*time.Second); got != "completed" {
		t.Errorf("a print after a layout that hung: %s", got)
	}
	burst("ended 10 failed", 3*time.Minute)
	if got := printed(t, 0, "view", n+"stuck")("end", 30*time.Second); got != "failed" {
		t.Errorf("a print of an app that still writes: %s", got)
	}
	if _, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	if got := printed(t, 0, "view", n+"anew")("end", time.Minute); got != "completed" {
		t.Errorf("a print of the app's new process: %s", got)
	}
	noSpooler(t)
	if left := downloads(t, 0, n); len(left) != 3 {
		t.Errorf("in Download: %q", left)
	}
}

func TestPrintInAProfile(t *testing.T) {
	phase(t, "")
	needPrint(t)
	user := cloneProfile(t, "it-print", true)
	if _, err := dev.ProfilesInstall(ctxFor(t, time.Minute), proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	noSpooler(t)
	s := watchSaved(t)
	n := strings.TrimSuffix(fresh("Profile bill "), dnsSuffix)
	if got := printed(t, user, "view", n)("end", time.Minute); got != "completed" {
		t.Fatalf("a print in a profile: %s", got)
	}
	if f := s.one(user, "/Download/"+n+".pdf", 20*time.Second); f.Package != probePkg || f.Kind != proto.SavedPrint {
		t.Errorf("a print in a profile: %+v", f)
	}
	isPDF(t, user, "/Download/"+n+".pdf")
	page := printed(t, user, "browser", n+" page")
	page("1 completed", time.Minute)
	page("2 failed", time.Minute)
	if at := downloads(t, 0, n); at != nil {
		t.Errorf("a profile's print at the main user: %q", at)
	}
	start := time.Now()
	if d := stopWithApp(ctxFor(t, 2*time.Minute), t, user); d > 20*time.Second {
		t.Errorf("a profile that printed took %v to stop", d)
	}
	t.Logf("a profile that printed stopped within %v", time.Since(start).Round(100*time.Millisecond))
}

func noSpooler(t *testing.T) {
	t.Helper()
	eventually(t, 45*time.Second, "the spooler ends", func() bool {
		r, err := dev.AppsRunning(ctxFor(t, time.Minute), proto.AppsRunning{Package: spoolerPkg})
		return err == nil && len(r.Processes) == 0
	})
}

// Android bound a spooler for every profile that starts, and a missing one held up starts and stops for up to a minute.
func TestProfilesStartNoSpooler(t *testing.T) {
	phase(t, "")
	needPrint(t)
	noSpooler(t)
	ctx := ctxFor(t, 5*time.Minute)
	users := make([]int, 4)
	for i := range users {
		start := time.Now()
		users[i] = cloneProfile(t, "it-many-"+strconv.Itoa(i), true)
		if d := time.Since(start); d > 15*time.Second {
			t.Errorf("profile %d took %v to start", users[i], d)
		}
	}
	for end := time.Now().Add(12 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: spoolerPkg})
		if err != nil || len(r.Processes) != 0 {
			t.Fatalf("a spooler runs though nobody prints: %+v %v", r, err)
		}
	}
	start := time.Now()
	for _, u := range users {
		if _, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: u}); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, 20*time.Second, "four profiles removed at once are gone", func() bool {
		r, err := dev.AppsRunning(ctx, proto.AppsRunning{})
		if err != nil {
			return false
		}
		for _, p := range r.Processes {
			for _, u := range users {
				if p.UID/100000 == u {
					return false
				}
			}
		}
		return true
	})
	t.Logf("four profiles gone after %v", time.Since(start).Round(100*time.Millisecond))
}
