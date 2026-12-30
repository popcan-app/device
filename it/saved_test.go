//go:build it && linux

package it

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

type savedFiles struct {
	t     *testing.T
	sub   *proto.Subscription
	after int64
}

func watchSaved(t *testing.T) *savedFiles {
	t.Helper()
	if err := dev.Hello().Require(proto.FeatureFilesSaved, proto.FeatureFileUsers); err != nil {
		t.Fatal(err)
	}
	r, err := dev.FilesRecent(ctxFor(t, time.Minute), proto.FilesRecentQuery{Limit: 1})
	if err != nil {
		t.Fatalf("files.recent: %v", err)
	}
	s := &savedFiles{t: t, sub: dev.Subscribe(256, proto.EventFilesSaved), after: r.Last}
	t.Cleanup(s.sub.Close)
	return s
}

func (s *savedFiles) recent() []proto.SavedFile {
	s.t.Helper()
	var out []proto.SavedFile
	for after := s.after; ; {
		r, err := dev.FilesRecent(ctxFor(s.t, time.Minute), proto.FilesRecentQuery{After: after, Limit: proto.MaxFilesRecent})
		if err != nil {
			s.t.Fatalf("files.recent: %v", err)
		}
		out = append(out, r.Files...)
		if !r.More {
			return out
		}
		after = r.Files[len(r.Files)-1].ID
	}
}

func (s *savedFiles) at(user int, path string) (found []proto.SavedFile) {
	s.t.Helper()
	for _, f := range s.recent() {
		if f.User == user && f.Path == path {
			found = append(found, f)
		}
	}
	return found
}

// one waits for the file and checks that it was told once, with its true size.
func (s *savedFiles) one(user int, path string, within time.Duration) proto.SavedFile {
	s.t.Helper()
	var found []proto.SavedFile
	eventually(s.t, within, fmt.Sprintf("%s of user %d is reported", path, user), func() bool {
		found = s.at(user, path)
		return len(found) > 0
	})
	fi, err := dev.FilesStat(ctxFor(s.t, time.Minute), proto.FilePath{User: user, Path: path})
	if len(found) != 1 || err != nil || fi.Size != found[0].Size || time.Since(time.UnixMilli(found[0].Time)).Abs() > 5*time.Minute {
		s.t.Errorf("%s of user %d: told %+v, there is %+v %v", path, user, found, fi, err)
	}
	return found[0]
}

func (s *savedFiles) event(path string, within time.Duration) {
	s.t.Helper()
	timeout := time.After(within)
	for {
		select {
		case e := <-s.sub.C:
			var v proto.FilesSaved
			if err := json.Unmarshal(e.Data, &v); err != nil || len(v.Files) == 0 || len(v.Files) > proto.MaxFilesSaved {
				s.t.Fatalf("files.saved: %s %v", e.Data, err)
			}
			for _, f := range v.Files {
				if f.Path == path {
					return
				}
			}
		case <-timeout:
			s.t.Fatalf("no event for %s", path)
		}
	}
}

func saveFile(t *testing.T, user int, how, name string) {
	t.Helper()
	params := url.Values{"save": {how}, "name": {name}}
	if said := probeIn(t, user, params, "save"); said != "done" {
		t.Fatalf("the probe saves %s: %s", how, said)
	}
}

func removeSaved(t *testing.T, user int, paths ...string) {
	t.Cleanup(func() {
		for _, p := range paths {
			_, _ = dev.FilesDelete(ctxFor(t, time.Minute), proto.FileDelete{User: user, Path: p})
		}
	})
}

func TestSavedFiles(t *testing.T) {
	phase(t, "")
	allFiles(t)
	s := watchSaved(t)
	n := fresh("saved-")
	path := func(name string) string { return "/Download/" + n + name }
	removeSaved(t, 0, path("media.txt"), path("path.txt"), path("part.bin"), path("slow.bin"), path("named.txt"), path("own.txt"))

	saveFile(t, 0, "media", n+"media.txt")
	s.event(path("media.txt"), 30*time.Second)
	if f := s.one(0, path("media.txt"), time.Second); f.Package != probePkg || f.Kind != proto.SavedByApp || f.Type != "text/plain" || f.Size != 3000 {
		t.Errorf("a file of the media store: %+v", f)
	}
	saveFile(t, 0, "path", n+"path.txt")
	if f := s.one(0, path("path.txt"), 20*time.Second); f.Package != probePkg || f.Kind != proto.SavedByApp || f.Type != "text/plain" {
		t.Errorf("a file written by its path: %+v", f)
	}
	saveFile(t, 0, "part", n+"part.bin")
	s.one(0, path("part.bin"), 20*time.Second)
	if was := s.at(0, path("part.bin.part")); was != nil {
		t.Errorf("an unfinished file was reported: %+v", was)
	}

	probe(t, 0, url.Values{"save": {"slow"}, "name": {n + "slow.bin"}})
	eventually(t, 20*time.Second, "the slow file starts", func() bool {
		_, err := dev.FilesStat(ctxFor(t, time.Minute), proto.FilePath{Path: path("slow.bin")})
		return err == nil
	})
	if f := s.one(0, path("slow.bin"), 30*time.Second); f.Size != 8000 {
		t.Errorf("a file was reported before it was whole: %+v", f)
	}

	if _, err := dev.FilesMove(ctxFor(t, time.Minute), proto.FileMove{From: path("path.txt"), To: path("named.txt")}); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.WriteFile(ctxFor(t, time.Minute), proto.FileWrite{Path: path("own.txt"), Size: 4}, strings.NewReader("mine")); err != nil {
		t.Fatal(err)
	}
	if f := s.one(0, path("own.txt"), 20*time.Second); !f.Own || f.Package != "" {
		t.Errorf("a file of our own: %+v", f)
	}
	if f := s.at(0, path("named.txt")); len(f) != 1 || f[0].ID > s.at(0, path("own.txt"))[0].ID {
		t.Errorf("a file with another name: %+v", f)
	}
}

func TestSavedFilesOfAProfile(t *testing.T) {
	phase(t, "")
	user := cloneProfile(t, "it-saved", true)
	ctx := ctxFor(t, 5*time.Minute)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	s := watchSaved(t)
	n := fresh("profile-") + ".txt"
	saveFile(t, user, "media", n)
	if f := s.one(user, "/Download/"+n, 20*time.Second); f.Package != probePkg || f.Kind != proto.SavedByApp {
		t.Errorf("a file of a profile: %+v", f)
	}
	r, err := dev.ReadFile(ctx, proto.FileRead{User: user, Path: "/Download/" + n})
	if err != nil {
		t.Fatalf("read from a profile: %v", err)
	}
	b, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil || len(b) != 3000 {
		t.Errorf("read %d bytes from a profile: %v", len(b), err)
	}
	w, err := dev.WriteFile(ctx, proto.FileWrite{User: user, Path: "/Documents/own.txt", Size: 4}, strings.NewReader("mine"))
	if err != nil || w.User != user {
		t.Fatalf("write into a profile: %+v %v", w, err)
	}
	if f := s.one(user, "/Documents/own.txt", 20*time.Second); !f.Own {
		t.Errorf("our own file in a profile: %+v", f)
	}
	if _, err := dev.FilesStat(ctx, proto.FilePath{Path: "/Documents/own.txt"}); !proto.IsCode(err, "not_found") {
		t.Errorf("a profile's file at the main user: %v", err)
	}
	if ls, err := dev.FilesList(ctx, proto.FilesList{User: user, Path: "/Documents"}); err != nil || len(ls.Entries) != 1 {
		t.Errorf("files.list of a profile: %+v %v", ls, err)
	}
	if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: user}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 30*time.Second, "a stopped profile has no storage", func() bool {
		_, err := dev.FilesList(ctx, proto.FilesList{User: user})
		return proto.IsCode(err, "not_found")
	})
}

func TestHundredsOfSavedFiles(t *testing.T) {
	phase(t, "")
	s := watchSaved(t)
	n := fresh("many-") + ".txt"
	saveFile(t, 0, "many", n)
	count := func() (c int) {
		for _, f := range s.recent() {
			if strings.HasSuffix(f.Path, n) {
				c++
			}
		}
		return c
	}
	t.Cleanup(func() {
		for i := range 300 {
			_, _ = dev.FilesDelete(ctxFor(t, time.Minute), proto.FileDelete{Path: fmt.Sprintf("/Download/%d%s", i, n)})
		}
	})
	eventually(t, time.Minute, "300 files are reported", func() bool { return count() >= 300 })
	time.Sleep(3 * time.Second)
	if c := count(); c != 300 {
		t.Errorf("%d files reported of 300", c)
	}
	events, told := 0, 0
	for len(s.sub.C) > 0 {
		var v proto.FilesSaved
		if err := json.Unmarshal((<-s.sub.C).Data, &v); err != nil || len(v.Files) > proto.MaxFilesSaved {
			t.Fatalf("files.saved: %d files, %v", len(v.Files), err)
		}
		events++
		told += len(v.Files)
	}
	t.Logf("%d events with %d files", events, told)
	if events == 0 || events > 100 {
		t.Errorf("%d events for 300 files", events)
	}
}

func TestFinishedDownloads(t *testing.T) {
	phase(t, "")
	user := cloneProfile(t, "it-downloaded", true)
	if _, err := dev.ProfilesInstall(ctxFor(t, time.Minute), proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	resetNet(t)
	s := watchSaved(t)
	body := bytes.Repeat([]byte("whole"), 20_000)
	var broken atomic.Int32
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"one"`)
		w.Header().Set("Content-Type", "application/pdf")
		if r.URL.Path == "/broken" && broken.Add(1) == 1 {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			_, _ = w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			time.Sleep(time.Second)
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	at := "download:http://" + l.Addr().String()

	n := fresh("download-")
	half := "/Download/" + n + "half.pdf"
	removeSaved(t, 0, "/Download/"+n+"a.pdf", half)
	saveFile(t, 0, at+"/broken", n+"half.pdf")
	for _, u := range []int{0, user} {
		saveFile(t, u, at+"/a", n+"a.pdf")
		f := s.one(u, "/Download/"+n+"a.pdf", 90*time.Second)
		if f.Package != probePkg || f.Kind != proto.SavedDownload || f.Size != int64(len(body)) || f.Type != "application/pdf" {
			t.Errorf("a download of user %d: %+v", u, f)
		}
	}
	eventually(t, 30*time.Second, "a download that breaks", func() bool { return broken.Load() > 0 })
	time.Sleep(8 * time.Second)
	if broken.Load() == 1 {
		if f := s.at(0, half); f != nil {
			t.Errorf("half a download was reported: %+v", f)
		}
	}
	if _, err := dev.NetDownloadsRetry(ctxFor(t, time.Minute), proto.NetDownloadsRetry{UIDs: []int{probeUID}}); err != nil {
		t.Fatalf("net.downloads.retry: %v", err)
	}
	if f := s.one(0, half, 2*time.Minute); f.Size != int64(len(body)) || f.Kind != proto.SavedDownload {
		t.Errorf("the download that broke: %+v", f)
	}
}

func TestSavedFilesOutliveARestart(t *testing.T) {
	phase(t, "stop")
	s := watchSaved(t)
	saveFile(t, 0, "media", "before-the-restart.txt")
	s.one(0, "/Download/before-the-restart.txt", 30*time.Second)
}

func TestSavedFilesAfterARestart(t *testing.T) {
	phase(t, "restart")
	r, err := dev.FilesRecent(ctxFor(t, time.Minute), proto.FilesRecentQuery{Limit: proto.MaxFilesRecent})
	if err != nil {
		t.Fatal(err)
	}
	for r.More {
		if r, err = dev.FilesRecent(ctxFor(t, time.Minute), proto.FilesRecentQuery{After: r.Files[len(r.Files)-1].ID, Limit: proto.MaxFilesRecent}); err != nil {
			t.Fatal(err)
		}
	}
	found := 0
	for _, f := range r.Files {
		if f.Path == "/Download/before-the-restart.txt" {
			found++
		}
	}
	if found != 1 || r.Last < r.Files[len(r.Files)-1].ID {
		t.Fatalf("after a restart the list says %+v", r)
	}
	_, _ = dev.FilesDelete(ctxFor(t, time.Minute), proto.FileDelete{Path: "/Download/before-the-restart.txt"})
}
