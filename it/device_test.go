//go:build it && linux

package it

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestHello(t *testing.T) {
	ctx := ctxFor(t, time.Minute)
	h := dev.Hello()
	if h.Protocol != "popcan.device" || h.Version != 1 {
		t.Fatalf("hello %s v%d", h.Protocol, h.Version)
	}
	if err := h.Require(proto.FeatureReady, proto.FeatureIsolation, proto.FeatureScreen, proto.FeatureWeb, proto.FeatureFiles,
		proto.FeatureLogs, proto.FeatureAppData, proto.FeatureMgmtNetworks, proto.FeaturePeerUID); err != nil {
		t.Fatal(err)
	}
	if h.Image == nil || h.Image.Android != "16" || h.UID < 10000 {
		t.Fatalf("hello image %+v uid %d", h.Image, h.UID)
	}
	st, err := dev.DeviceState(ctx)
	if err != nil || !st.Ready {
		t.Fatalf("device.state ready=%v: %v", st.Ready, err)
	}
	pinned, err := proto.Dial(ctx, proto.PeerDialer{Dialer: proto.AbstractDialer{}, UID: uint32(h.UID)}, proto.Options{Conns: 1})
	if err != nil {
		t.Fatalf("dial pinned to uid %d: %v", h.UID, err)
	}
	_ = pinned.Close()
	if c, err := (proto.PeerDialer{Dialer: proto.AbstractDialer{}, UID: 1}).Dial(ctx, proto.SocketDevice); !errors.Is(err, proto.ErrPeer) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("dial pinned to uid 1: %v", err)
	}
}

func TestUI(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	since := time.Now().UnixMilli() - 1000
	if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg}); err != nil {
		t.Fatal(err)
	}
	box := proto.Selector{Role: "textbox", Name: "Message", Package: probePkg}
	if _, err := dev.UiWait(ctx, proto.UIWait{Selector: box, TimeoutMs: 15000}); err != nil {
		t.Fatalf("ui.wait: %v", err)
	}
	m, err := dev.UiFind(ctx, proto.UIFind{Selector: box})
	if err != nil || len(m.Matches) == 0 || !m.Matches[0].Editable {
		t.Fatalf("ui.find: %d matches: %v", len(m.Matches), err)
	}
	if _, err := dev.UiAct(ctx, proto.UIAct{Ref: m.Matches[0].Ref, Action: "setText", Value: "popcan it"}); err != nil {
		t.Fatalf("ui.act: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE text popcan it" }, 20*time.Second)
	m, err = dev.UiFind(ctx, proto.UIFind{Selector: proto.Selector{Text: "popcan it", Package: probePkg}})
	if err != nil || len(m.Matches) == 0 {
		t.Fatalf("ui.find text: %d matches: %v", len(m.Matches), err)
	}
	tree, err := dev.UiTree(ctx, proto.UITree{})
	if err != nil || len(tree.Windows) == 0 {
		t.Fatalf("ui.tree: %v", err)
	}
	brief, err := dev.UiTree(ctx, proto.UITree{Brief: true})
	if err != nil || len(brief.Windows) == 0 {
		t.Fatalf("brief ui.tree: %v", err)
	}
	texts := 0
	var walk func(ns []proto.Node)
	walk = func(ns []proto.Node) {
		for _, n := range ns {
			if n.Text == "popcan it" {
				texts++
			}
			if n.NodeID != "" || !reflect.DeepEqual(n.NodeSemantics, proto.NodeSemantics{}) {
				t.Fatalf("a brief node carries more: %+v", n)
			}
			walk(n.Children)
		}
	}
	for _, w := range brief.Windows {
		walk(w.Nodes)
	}
	if texts == 0 {
		t.Fatal("the brief tree has lost the text")
	}
}

func TestNoStatusBar(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"bars": {"1"}})
	prefix := "PROBE bars " + id + " "
	if got := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, 30*time.Second); got != prefix+"window=0 inset=0" {
		t.Fatal(got)
	}
}

func TestLauncherApps(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	prefix := "PROBE launcher " + probe(t, 0, url.Values{"launcher": {"1"}}) + " "
	apps := strings.Fields(strings.TrimPrefix(probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, 30*time.Second), prefix))
	if !slices.Contains(apps, probePkg) || !slices.Contains(apps, "org.chromium.chrome") || slices.Contains(apps, "com.android.webview") {
		t.Fatalf("launcher apps %v", apps)
	}
}

func TestDisplays(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 4*time.Minute)
	web := serveWeb(t)
	shot, err := dev.DisplayScreenshot(ctx, proto.Screenshot{ID: 0, Format: "jpeg", Quality: 70, MaxSide: 720})
	if err != nil || shot.Height != 720 || !isJPEG(shot.JPEG) {
		t.Fatalf("display 0 screenshot %dx%d: %v", shot.Width, shot.Height, err)
	}
	var ids []int
	t.Cleanup(func() {
		for _, id := range ids {
			_ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: id})
		}
	})
	sizes := [][2]int{{720, 1280}, {720, 1440}, {800, 1280}}
	for i, sz := range sizes {
		d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: sz[0], Height: sz[1], DPI: 320})
		if err != nil {
			t.Fatalf("display.create: %v", err)
		}
		ids = append(ids, d.ID)
		if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: d.ID, URL: fmt.Sprintf("%s/display/%d", web, i)}); err != nil {
			t.Fatalf("browser.open on %d: %v", d.ID, err)
		}
	}
	for i := range ids {
		waitPage(t, -1, fmt.Sprintf("/display/%d", i))
	}
	for i, id := range ids {
		var s proto.ScreenshotResult
		for range 20 {
			s, err = dev.DisplayScreenshot(ctx, proto.Screenshot{ID: id, Format: "jpeg"})
			if err == nil {
				break
			}
			time.Sleep(time.Second)
		}
		if err != nil || s.Width != sizes[i][0] || s.Height != sizes[i][1] || !isJPEG(s.JPEG) {
			t.Fatalf("display %d screenshot %dx%d: %v", id, s.Width, s.Height, err)
		}
	}
	type result struct {
		id  int
		err error
	}
	done := make(chan result, len(ids))
	for _, id := range ids {
		go func() { done <- result{id, streamStarts(t, id)} }()
	}
	for range ids {
		if r := <-done; r.err != nil {
			t.Errorf("display %d stream: %v", r.id, r.err)
		}
	}
	t.Run("pages", func(t *testing.T) {
		for i, id := range ids {
			waitPage(t, id, fmt.Sprintf("/display/%d", i))
		}
	})
}

func streamStarts(t *testing.T, display int) error {
	ctx := ctxFor(t, 45*time.Second)
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: display, MaxSize: 720, MaxFps: 30})
	if err != nil {
		return err
	}
	defer st.Close()
	if st.Header.Display != display || st.Header.Codec != "h264" || st.Header.Format != "annexb" || st.Header.Width == 0 {
		return fmt.Errorf("header %+v", st.Header)
	}
	go func() {
		<-ctx.Done()
		_ = st.Close()
	}()
	_ = st.Keyframe()
	seen := map[byte]bool{}
	var buf []byte
	chunk := make([]byte, 64<<10)
	for !(seen[7] && seen[8] && seen[5]) {
		n, err := st.Read(chunk)
		if err != nil {
			return fmt.Errorf("after NAL types %v: %w", seen, err)
		}
		buf = append(buf, chunk[:n]...)
		for _, typ := range nalTypes(buf) {
			seen[typ] = true
		}
		if len(buf) > 8<<20 {
			return fmt.Errorf("8 MiB without SPS, PPS and IDR: %v", seen)
		}
	}
	return nil
}

func TestScreenFrames(t *testing.T) {
	ctx := ctxFor(t, 45*time.Second)
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 720, MaxFps: 30, BitRate: 4_000_000, Framing: proto.FramingLength})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	next := func() []byte {
		b, err := st.Frame()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(b, []byte{0, 0, 0, 1}) {
			t.Fatalf("a frame of %d bytes starts inside a NAL", len(b))
		}
		return b
	}
	_ = st.Keyframe()
	seen := map[byte]bool{}
	for !(seen[7] && seen[8] && seen[5]) {
		for _, typ := range nalTypes(next()) {
			seen[typ] = true
		}
	}
	if err := st.BitRate(300_000); err != nil {
		t.Fatal(err)
	}
	for {
		l, err := dev.DisplayStreams(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range l.Streams {
			if s.Display == 0 && s.BitRate == 300_000 {
				_ = st.Keyframe()
				next()
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func nalTypes(b []byte) []byte {
	var out []byte
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			out = append(out, b[i+3]&0x1f)
			i += 2
		}
	}
	return out
}

func isJPEG(b []byte) bool {
	_, err := jpeg.DecodeConfig(bytes.NewReader(b))
	return err == nil
}

func waitPage(t *testing.T, display int, path string) proto.WebPage {
	t.Helper()
	ctx := ctxFor(t, pageTimeout)
	var seen []string
	for {
		p, err := dev.WebPages(ctx, proto.WebPagesRequest{})
		if err != nil {
			seen = []string{err.Error()}
		} else {
			seen = seen[:0]
			for _, pg := range p.Pages {
				d := -1
				if pg.Display != nil {
					d = *pg.Display
				}
				seen = append(seen, fmt.Sprintf("%s@%d", pg.URL, d))
				if strings.HasSuffix(pg.URL, path) && pg.Title != "" && (display < 0 || d == display) {
					return pg
				}
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("display %d: no page %s among %v", display, path, seen)
		case <-time.After(time.Second):
		}
	}
}

const webPort = "17080"

var pageTimeout = time.Minute

func serveWeb(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html><head><title>Popcan it %[1]s</title></head><body style="background:#f80">
<nav><a href="/elsewhere">Elsewhere</a></nav><main><h1>Integration page</h1><p>Served at %[1]s for the suite.</p>
<ul><li>first item</li><li>second item</li></ul><p style="display:none">hidden paragraph</p></main></body></html>`, r.URL.Path)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://127.0.0.1:" + webPort
}

func TestWeb(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	web := serveWeb(t)
	if _, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: 0, URL: web + "/page"}); err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	pg := waitPage(t, 0, "/page")
	if pg.Browser == "" || pg.Title != "Popcan it /page" {
		t.Fatalf("page %+v", pg)
	}
	md, err := dev.WebMarkdown(ctx, proto.WebSnapshotRequest{Page: pg.Page})
	if err != nil {
		t.Fatalf("web.markdown: %v", err)
	}
	if !strings.Contains(md.Content, "# Integration page") || !strings.Contains(md.Content, "second item") || strings.Contains(md.Content, "hidden paragraph") {
		t.Fatalf("web.markdown: %d bytes without the expected structure", len(md.Content))
	}
	snap, err := dev.WebSnapshot(ctx, proto.WebSnapshotRequest{Page: pg.Page, Format: "text"})
	if err != nil || snap.URL != web+"/page" || !strings.Contains(snap.Content, "Integration page") {
		t.Fatalf("web.snapshot: %v", err)
	}
	links, err := dev.WebLinks(ctx, proto.WebSnapshotRequest{Page: pg.Page, Main: new(false)})
	if err != nil || len(links.Links) == 0 {
		t.Fatalf("web.links: %d: %v", len(links.Links), err)
	}
}

func TestNotifications(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	sub := dev.Subscribe(64, proto.EventNotificationPosted)
	defer sub.Close()
	since := time.Now().UnixMilli() - 1000
	probe(t, 0, url.Values{"notify": {"1"}})
	var n proto.Notification
	for n.Key == "" {
		select {
		case <-ctx.Done():
			t.Fatal("no notification.posted from the probe")
		case e := <-sub.C:
			x, err := proto.DecodeEvent[proto.Notification](e)
			if err == nil && x.Package == probePkg && x.Title == "Ada" {
				n = x
			}
		}
	}
	reply := -1
	for _, a := range n.Actions {
		if len(a.Inputs) > 0 && a.Inputs[0].Key == "text" {
			reply = a.Index
		}
	}
	if reply < 0 {
		t.Fatalf("no inline reply among %d actions", len(n.Actions))
	}
	if err := dev.NotificationsAction(ctx, proto.NotificationActionRequest{Key: n.Key, Index: reply, Inputs: map[string]string{"text": "on my way"}}); err != nil {
		t.Fatalf("notifications.action: %v", err)
	}
	probeLog(t, since, func(s string) bool { return s == "PROBE action reply text=on my way" }, 20*time.Second)
	_ = dev.NotificationsDismiss(ctx, proto.NotificationDismiss{Key: n.Key})
}

func TestFiles(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	data := make([]byte, 3<<20)
	_, _ = rand.Read(data)
	sum := sha256.Sum256(data)
	dir := "/Download/popcan-it"
	_, _ = dev.FilesDelete(ctx, proto.FileDelete{Path: dir, Recursive: true})
	w, err := dev.WriteFile(ctx, proto.FileWrite{Path: dir + "/a.bin", Size: int64(len(data))}, bytes.NewReader(data))
	if err != nil || w.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("write: %v", err)
	}
	if _, err := dev.FilesMove(ctx, proto.FileMove{From: dir + "/a.bin", To: dir + "/b.bin"}); err != nil {
		t.Fatalf("files.move: %v", err)
	}
	ls, err := dev.FilesList(ctx, proto.FilesList{Path: dir})
	if err != nil || len(ls.Entries) != 1 || ls.Entries[0].Name != "b.bin" || ls.Entries[0].Size != int64(len(data)) {
		t.Fatalf("files.list: %+v: %v", ls.Entries, err)
	}
	r, err := dev.ReadFile(ctx, proto.FileRead{Path: dir + "/b.bin"})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	back, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil || !bytes.Equal(back, data) {
		t.Fatalf("read back %d bytes: %v", len(back), err)
	}
	was, err := dev.FilesStat(ctx, proto.FilePath{Path: dir + "/b.bin"})
	if err != nil {
		t.Fatalf("files.stat: %v", err)
	}
	edit := proto.FileWrite{Path: dir + "/b.bin", Size: 4, Expect: &proto.FileExpect{Size: was.Size, Mtime: was.Mtime}}
	if w, err := dev.WriteFile(ctx, edit, strings.NewReader("mine")); err != nil || w.Total != 4 {
		t.Fatalf("write over the file that was read: %+v, %v", w, err)
	}
	if _, err := dev.WriteFile(ctx, edit, strings.NewReader("late")); !proto.IsCode(err, "conflict") {
		t.Fatalf("write over a file that changed: %v", err)
	}
	if fi, err := dev.FilesStat(ctx, proto.FilePath{Path: dir + "/b.bin"}); err != nil || fi.Size != 4 {
		t.Fatalf("the refused write left %+v, %v", fi, err)
	}
	if _, err := dev.FilesDelete(ctx, proto.FileDelete{Path: dir}); !proto.IsCode(err, "conflict") {
		t.Fatalf("delete non-empty dir: %v", err)
	}
	if _, err := dev.FilesDelete(ctx, proto.FileDelete{Path: dir, Recursive: true}); err != nil {
		t.Fatalf("files.delete: %v", err)
	}
	if _, err := dev.FilesList(ctx, proto.FilesList{Path: "/Android/data"}); !proto.IsCode(err, "rejected") {
		t.Fatalf("Android/data: %v", err)
	}
}

func TestAppData(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	audit := dev.Subscribe(16, proto.EventAppDataAudit)
	defer audit.Close()
	content := []byte("popcan it app data\n")
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	for _, d := range []string{"data/", "data/files/"} {
		_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: d, Mode: 0o771})
	}
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "data/files/it.txt", Mode: 0o600, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()
	imp, err := dev.ImportAppData(ctx, proto.AppDataImport{Package: probePkg, Size: int64(tb.Len()), Parts: []string{"data"}}, &tb)
	if err != nil || imp.Entries < 1 {
		t.Fatalf("import: %+v: %v", imp, err)
	}
	rc, err := dev.ExportAppData(ctx, proto.AppDataExport{Package: probePkg, Parts: []string{"data"}})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	defer rc.Close()
	tr := tar.NewReader(rc)
	found := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("export tar: %v", err)
		}
		if h.Name == "data/files/it.txt" {
			b, _ := io.ReadAll(tr)
			found = bytes.Equal(b, content) && h.Uid == probeUID
		}
	}
	if !found {
		t.Fatal("exported archive lacks the imported file with the app's uid")
	}
	select {
	case <-audit.C:
	case <-ctx.Done():
		t.Fatal("no appdata.audit")
	}
}

func TestLogs(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, time.Minute)
	f, err := dev.FollowLogs(ctx, proto.LogFollow{LogFilter: proto.LogFilter{Package: probePkg, Tag: "PopcanProbe"}})
	if err != nil {
		t.Fatalf("follow: %v", err)
	}
	defer f.Close()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, url.Values{"net": {"tcp:127.0.0.1:" + webPort}})
	want := "PROBE net " + id + " done"
	got := make(chan error, 1)
	go func() {
		for {
			e, err := f.Next()
			if err != nil {
				got <- err
				return
			}
			if e.Message == want && e.Level == "I" {
				got <- nil
				return
			}
		}
	}()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("follow: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("followed log never showed the probe's line")
	}
	r, err := dev.LogsRead(ctx, proto.LogFilter{Package: probePkg, Since: since, Level: "I", Max: 100})
	if err != nil || len(r.Entries) == 0 {
		t.Fatalf("logs.read: %v", err)
	}
	for _, e := range r.Entries {
		if e.UID != probeUID {
			t.Fatalf("logs.read by package returned uid %d", e.UID)
		}
	}
	r, err = dev.LogsRead(ctx, proto.LogFilter{Tag: "popcan-net", Max: 1000})
	if err != nil || !slices.ContainsFunc(r.Entries, func(e proto.LogEntry) bool { return e.UID == 0 && strings.HasPrefix(e.Message, "available: ") }) {
		t.Errorf("no start line of popcan-net in the log: %+v, %v", r.Entries, err)
	}
}

func TestScreenshotAfterIdle(t *testing.T) {
	phase(t, "")
	const step = 6 * time.Second
	page := fmt.Sprintf("data:text/html,<script>setInterval(()=>{document.documentElement.style.background=`rgb(${Math.floor(Date.now()/%d)%%25256},0,0)`},100)</script>", step.Milliseconds())
	for name, open := range map[string]func(ctx context.Context, display int) error{
		"browser": func(ctx context.Context, display int) error {
			_, err := dev.BrowserOpen(ctx, proto.BrowserOpen{Display: display, URL: page})
			return err
		},
		"webview": func(ctx context.Context, display int) error {
			probe(t, display, url.Values{"web": {page}})
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := ctxFor(t, 3*time.Minute)
			d, err := dev.DisplayCreate(ctx, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 280})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = dev.DisplayRemove(ctxFor(t, 30*time.Second), proto.DisplayRef{ID: d.ID}) })
			if err := open(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
			behind := func() int64 {
				now := time.Now().UnixMilli() / step.Milliseconds()
				r, err := dev.DisplayScreenshot(ctx, proto.Screenshot{ID: d.ID})
				if err != nil {
					t.Fatalf("display.screenshot: %v", err)
				}
				img, err := png.Decode(bytes.NewReader(r.PNG))
				if err != nil {
					t.Fatal(err)
				}
				red, green, _, _ := img.At(360, 900).RGBA()
				if green != 0 {
					return 256
				}
				return (now - int64(red>>8)) & 255
			}
			for end := time.Now().Add(pageTimeout); behind() > 1; time.Sleep(time.Second) {
				if time.Now().After(end) {
					t.Fatal("the page never showed")
				}
			}
			for range 4 {
				time.Sleep(time.Until(time.Now().Truncate(step).Add(step + 2*time.Second)))
				if n := behind(); n != 0 {
					t.Errorf("the screenshot shows the page %d changes ago, 2 s after the last change", n)
				}
			}
		})
	}
}
