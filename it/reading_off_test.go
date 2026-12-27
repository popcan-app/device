//go:build it && linux

package it

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestOffEndsTheReadsThatRun(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
	})
	setReading(t, proto.ReadingHidden)
	item := row(t, 0)
	never := item
	never.Name = "Nothing is called this"

	for _, mode := range []string{proto.ReadingHidden, proto.ReadingVisible} {
		setReading(t, mode)
		waited := make(chan error, 1)
		go func() {
			_, err := dev.UiWait(ctx, proto.UIWait{Selector: never, TimeoutMs: 60000})
			waited <- err
		}()
		time.Sleep(time.Second)
		began := time.Now()
		if _, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingOff}); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("%s: off took %v while a read ran", mode, took)
		}
		if err := <-waited; !proto.IsCode(err, proto.CodeReadingOff) || time.Since(began) > 5*time.Second {
			t.Errorf("%s: a wait that ran ended after %v with %v", mode, time.Since(began), err)
		}

		full, refused, half := 0, 0, 0
		for i := range 20 {
			setReading(t, mode)
			if r, err := dev.UiFind(ctx, proto.UIFind{Selector: item}); err != nil || len(r.Matches) != 1 {
				t.Fatalf("%s, round %d: the first read: %d matches, %v", mode, i, len(r.Matches), err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					r, err := dev.UiFind(ctx, proto.UIFind{Selector: item})
					switch {
					case proto.IsCode(err, proto.CodeReadingOff):
						refused++
						return
					case err != nil || len(r.Matches) != 1:
						t.Logf("%s, round %d: %d matches, %v", mode, i, len(r.Matches), err)
						half++
						return
					}
					full++
				}
			}()
			time.Sleep(time.Duration(20+7*i) * time.Millisecond)
			if _, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingOff}); err != nil {
				t.Fatal(err)
			}
			<-done
		}
		t.Logf("%s: %d full answers, %d refused, %d neither", mode, full, refused, half)
		if half > 0 {
			t.Errorf("%s: %d reads answered with less than the display shows", mode, half)
		}
	}
}

func TestTheFirstReadAfterOffFindsWhatABusyAppShows(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
	})
	setReading(t, proto.ReadingHidden)
	item := row(t, 0)
	for _, mode := range []string{proto.ReadingHidden, proto.ReadingVisible} {
		missed := 0
		for i := range 10 {
			setReading(t, mode)
			if _, err := dev.UiFind(ctx, proto.UIFind{Selector: item}); err != nil {
				t.Fatal(err)
			}
			since := time.Now().UnixMilli() - 1000
			busy := "1"
			if i == 0 {
				busy = "4"
			}
			id := probe(t, 0, url.Values{"block": {busy}})
			probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE block "+id+" pid=") }, 30*time.Second)
			time.Sleep(time.Duration(40*i) * time.Millisecond)
			setReading(t, proto.ReadingOff)
			setReading(t, mode)
			for look := range 3 {
				r, err := dev.UiFind(ctx, proto.UIFind{Selector: item})
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Matches) != 1 {
					t.Logf("%s, round %d, look %d: %d matches", mode, i, look, len(r.Matches))
					missed++
				}
			}
		}
		if missed > 0 {
			t.Errorf("%s: %d of 30 reads missed an element the display showed", mode, missed)
		}
	}
}

func TestAPageIsReadWhileHidden(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 5*time.Minute)
	web, _ := serveLinks(t)
	d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 1080, Height: 1920, DPI: 320})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := ctxFor(t, time.Minute)
		_ = dev.DisplayRemove(ctx, proto.DisplayRef{ID: d.ID})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
		_, _ = dev.AppsStop(ctx, proto.PackageRef{Package: chromiumPkg})
		_, _ = dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingHidden})
	})
	setReading(t, proto.ReadingOff)
	setReading(t, proto.ReadingHidden)
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: d.ID, URL: web + "/hidden"}); err != nil {
		t.Fatal(err)
	}
	link := proto.Selector{Name: "Link 1", Exact: true, Display: &d.ID}
	began := time.Now()
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: link, TimeoutMs: 60000}); err != nil {
		t.Fatalf("the page's content: %v", err)
	}
	t.Logf("the page was read after %v", time.Since(began).Round(time.Millisecond))
	read := time.Now()
	since := read.UnixMilli() - 1000
	reader, listed := noticed(t)
	if reader != "true" || listed != "true" {
		t.Errorf("after a page: an app sees reader %s, listed %s", reader, listed)
	}
	probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE reader ") && strings.HasSuffix(s, " false") }, 40*time.Second)
	t.Logf("let go after %v", time.Since(read).Round(time.Millisecond))
	if reader, listed := noticed(t); reader != "false" || listed != "false" {
		t.Errorf("15 s after a page: an app sees reader %s, listed %s", reader, listed)
	}
}

func TestOffIsNotUndoneByAListSetMeanwhile(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	ctx := ctxFor(t, 3*time.Minute)
	none := []string{}
	t.Cleanup(func() {
		_, _ = dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{Mode: proto.ReadingHidden, ExcludePackages: &none})
	})
	undone := 0
	for range 20 {
		setReading(t, proto.ReadingHidden)
		stop, stopped := make(chan struct{}), make(chan error, 1)
		go func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					stopped <- nil
					return
				default:
				}
				list := []string{"com.example.a", "com.example.b"}[:1+i%2]
				if _, err := dev.A11ySet(ctx, proto.A11yConfig{ExcludePackages: &list}); err != nil {
					stopped <- err
					return
				}
			}
		}()
		time.Sleep(30 * time.Millisecond)
		_, err := dev.A11ySet(ctx, proto.A11yConfig{Mode: proto.ReadingOff})
		time.Sleep(50 * time.Millisecond)
		close(stop)
		if stopErr := <-stopped; err != nil || stopErr != nil {
			t.Fatal(err, stopErr)
		}
		st, err := dev.A11yState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode != proto.ReadingOff {
			undone++
		}
	}
	if undone > 0 {
		t.Errorf("%d of 20 times reading was on again after off", undone)
	}
}

func TestAnAgentsPageReadEndsWithOff(t *testing.T) {
	phase(t, "")
	if err := dev.Hello().Require(proto.FeatureReadingModes); err != nil {
		t.Skip(err)
	}
	owner := ctxFor(t, 3*time.Minute)
	agent := proto.AsAgent(owner)
	t.Cleanup(func() {
		_, _ = dev.A11ySet(ctxFor(t, 30*time.Second), proto.A11yConfig{Mode: proto.ReadingHidden})
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: chromiumPkg})
	})
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan struct{}, 8)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/slow" {
			asked <- struct{}{}
			time.Sleep(3 * time.Second)
		}
		_, _ = io.WriteString(w, "<!doctype html><title>Popcan it</title><p>Text")
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	web := "http://127.0.0.1:" + webPort
	setReading(t, proto.ReadingHidden)
	if _, err := dev.BrowserOpen(owner, proto.BrowserOpen{Display: 0, URL: web + "/off"}); err != nil {
		t.Fatal(err)
	}
	page := waitPage(t, 0, "/off")
	ended := make(chan error, 1)
	go func() {
		_, err := dev.WebNavigate(agent, proto.WebNavigate{Page: page.Page, URL: web + "/slow"})
		ended <- err
	}()
	select {
	case <-asked:
	case err := <-ended:
		t.Fatalf("the page was not asked for: %v", err)
	}
	if _, err := dev.A11ySet(owner, proto.A11yConfig{Mode: proto.ReadingOff}); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; !proto.IsCode(err, proto.CodeReadingOff) {
		t.Errorf("an agent's page call that ran when reading went off: %v", err)
	}
}
