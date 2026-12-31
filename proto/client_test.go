package proto_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

func dial(t *testing.T, st prototest.State) (*prototest.Server, *proto.Client) {
	t.Helper()
	srv := prototest.New(st)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, srv.Dialer(), proto.Options{Conns: 2, Backoff: func(int) time.Duration { return time.Millisecond }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		srv.Close()
	})
	return srv, c
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestRoundTrip(t *testing.T) {
	st := prototest.Default()
	st.Logs = []proto.LogEntry{
		{Time: 1, PID: 10, UID: 10100, Level: "I", Tag: "app", Message: "one", Buffer: "main"},
		{Time: 2, PID: 11, UID: 10101, Level: "E", Tag: "other", Message: "two", Buffer: "main"},
	}
	st.Screen = []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x68, 0, 0, 0, 1, 0x65}
	srv, c := dial(t, st)
	x := ctx(t)

	h := c.Hello()
	if h.Check() != nil || !h.Has(proto.FeatureWeb) || h.Image == nil || h.Image.SDK != 36 {
		t.Fatalf("hello %+v", h)
	}
	if p, err := c.Ping(x); err != nil || p.Version != proto.Version {
		t.Fatalf("ping %+v %v", p, err)
	}

	m, err := c.UiFind(x, proto.UIFind{Selector: proto.Selector{Role: "button", Name: "send"}})
	if err != nil || len(m.Matches) != 1 || m.Matches[0].Ref != "w1:0.1" {
		t.Fatalf("ui.find %+v %v", m, err)
	}
	if a, err := c.UiAct(x, proto.UIAct{Selector: proto.Selector{Role: "textbox"}, Action: "setText", Value: "hi"}); err != nil || a.Ref != "w1:0.0" {
		t.Fatalf("ui.act %+v %v", a, err)
	}
	if _, err := c.UiFind(x, proto.UIFind{Selector: proto.Selector{Near: &proto.Selector{}, Above: &proto.Selector{}}}); !errors.Is(err, proto.ErrInvalid) {
		t.Fatalf("two positional keys: %v", err)
	}

	d, err := c.DisplayCreate(x, proto.DisplayCreate{Width: 720, Height: 1280, DPI: 320})
	if err != nil || !d.Popcan || d.Width != 720 {
		t.Fatalf("display.create %+v %v", d, err)
	}
	shot, err := c.DisplayScreenshot(x, proto.Screenshot{ID: d.ID, Format: "jpeg", MaxSide: 640})
	if err != nil || shot.Height != 640 || len(shot.Image()) == 0 || shot.PNG != nil {
		t.Fatalf("screenshot %dx%d %v", shot.Width, shot.Height, err)
	}
	if _, err := c.DisplayScreenshot(x, proto.Screenshot{ID: 99}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("unknown display: %v", err)
	}
	if q, err := c.Lane(d.ID).InputTap(x, proto.Tap{Display: d.ID, X: 1, Y: 2, Wait: proto.Bool(false)}); err != nil || !q.Queued {
		t.Fatalf("wait:false %+v %v", q, err)
	}

	installed := c.Subscribe(4, proto.EventPackagesInstalled)
	body := bytes.Repeat([]byte("apk"), 1000)
	if up, err := c.Upload(x, proto.UploadHeader{ID: "game", Name: "game.apk", Size: int64(len(body))}, bytes.NewReader(body)); err != nil || up.Size != int64(len(body)) {
		t.Fatalf("upload %+v %v", up, err)
	}
	if _, err := c.PackagesInstall(x, proto.InstallRequest{Upload: "game"}); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-installed.C:
		p, err := proto.DecodeEvent[proto.PackagesInstalled](e)
		if err != nil || p.ID != "game" {
			t.Fatalf("installed %+v %v", p, err)
		}
	case <-x.Done():
		t.Fatal("no packages.installed")
	}
	if _, err := c.Upload(x, proto.UploadHeader{ID: "bad id", Size: 1}, strings.NewReader("x")); !errors.Is(err, proto.ErrInvalid) {
		t.Fatalf("bad upload id: %v", err)
	}

	content := bytes.Repeat([]byte("0123456789"), 5000)
	w, err := c.WriteFile(x, proto.FileWrite{Path: "/Download/a.bin", Size: int64(len(content))}, bytes.NewReader(content))
	if err != nil || w.Size != int64(len(content)) {
		t.Fatalf("write %+v %v", w, err)
	}
	r, err := c.ReadFile(x, proto.FileRead{Path: "/Download/a.bin", Offset: 10})
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil || !bytes.Equal(got, content[10:]) || r.Header.Total != int64(len(content)) {
		t.Fatalf("read %d bytes, %v", len(got), err)
	}
	if l, err := c.FilesList(x, proto.FilesList{Path: "/Download"}); err != nil || l.Total != 1 || l.Entries[0].Name != "a.bin" {
		t.Fatalf("files.list %+v %v", l, err)
	}
	if _, err := c.ReadFile(x, proto.FileRead{Path: "/Android/data/x"}); !proto.IsCode(err, proto.CodeRejected) {
		t.Fatalf("app-private path: %v", err)
	}

	logs, err := c.LogsRead(x, proto.LogFilter{Level: "W"})
	if err != nil || len(logs.Entries) != 1 || logs.Entries[0].Message != "two" {
		t.Fatalf("logs.read %+v %v", logs, err)
	}
	follow, err := c.FollowLogs(x, proto.LogFollow{LogFilter: proto.LogFilter{Tag: "app"}})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := follow.Next(); err != nil || e.Message != "one" {
		t.Fatalf("follow %+v %v", e, err)
	}
	follow.Close()

	screen, err := c.OpenScreen(x, proto.ScreenRequest{Display: 0, MaxSize: 1280})
	if err != nil || screen.Header.Codec != "h264" || screen.Header.Height != 1280 {
		t.Fatalf("screen %+v %v", screen, err)
	}
	head := make([]byte, len(st.Screen))
	if _, err := io.ReadFull(screen, head); err != nil || !bytes.Equal(head, st.Screen) {
		t.Fatalf("stream %x %v", head, err)
	}
	if err := screen.Keyframe(); err != nil {
		t.Fatal(err)
	}
	for srv.Keyframes() == 0 && x.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	screen.Close()
	if _, err := c.OpenScreen(x, proto.ScreenRequest{Display: 42}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("unknown display stream: %v", err)
	}

	pages, err := c.WebPages(x, proto.WebPagesRequest{Display: proto.Int(0)})
	if err != nil || len(pages.Pages) != 1 {
		t.Fatalf("web.pages %+v %v", pages, err)
	}
	md, err := c.WebMarkdown(x, proto.WebSnapshotRequest{Page: pages.Pages[0].Page})
	if err != nil || md.Content != "# Example\n" || md.Format != proto.WebMarkdown {
		t.Fatalf("web.markdown %+v %v", md, err)
	}
	links, err := c.WebSnapshot(x, proto.WebSnapshotRequest{Page: pages.Pages[0].Page, Format: proto.WebLinks})
	if err != nil || len(links.Links) != 1 {
		t.Fatalf("links %+v %v", links, err)
	}

	changed := c.Subscribe(4, "net.*")
	ns, err := c.NetAppsSet(x, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: "app.example", Route: proto.Some("pl"), Mitm: proto.Some(true)}}})
	if err != nil || len(ns.Apps) != 1 || ns.Apps[0].Route != "pl" || !ns.Apps[0].Mitm || ns.NewApps != "reject" {
		t.Fatalf("net.apps.set %+v %v", ns, err)
	}
	if e := <-changed.C; e.Name != proto.EventNetChanged {
		t.Fatalf("event %s", e.Name)
	}
	ns, err = c.NetDnsSet(x, proto.NetDNSSet{Port: proto.Some(7053)})
	if err != nil || ns.DNS == nil || ns.DNS.Port != 7053 || ns.DNS.All || ns.Apps[0].DNS {
		t.Fatalf("net.dns.set %+v %v", ns, err)
	}
	if e := <-changed.C; e.Name != proto.EventNetChanged {
		t.Fatalf("event %s", e.Name)
	}
	ns, err = c.NetAppsSet(x, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: "app.example", Route: proto.Some("direct"), Mitm: proto.Some(false)}}})
	if err != nil || !ns.Apps[0].DNS || ns.NewApps != "default" {
		t.Fatalf("net.apps.set direct %+v %v", ns, err)
	}
	<-changed.C
	ns, err = c.NetAppsSet(x, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: "app.example", DNS: proto.Some(false)}}})
	if err != nil || ns.Apps[0].DNS {
		t.Fatalf("net.apps.set dns false %+v %v", ns, err)
	}
	<-changed.C
	ns, err = c.NetAppsSet(x, proto.NetAppsSet{Apps: []proto.NetAppChoice{{Package: "app.example", DNS: proto.Clear[bool]()}}})
	if err != nil || !ns.Apps[0].DNS {
		t.Fatalf("net.apps.set dns null %+v %v", ns, err)
	}
	<-changed.C
	if ns, err = c.NetDnsSet(x, proto.NetDNSSet{Port: proto.Clear[int]()}); err != nil || ns.DNS != nil || ns.Apps[0].DNS {
		t.Fatalf("net.dns.set off %+v %v", ns, err)
	}
	<-changed.C
	if _, err := c.NetDnsSet(x, proto.NetDNSSet{}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("net.dns.set without port: %v", err)
	}

	if _, err := c.Raw(x, "no.such.method", nil); !proto.IsCode(err, proto.CodeUnknownMethod) {
		t.Fatalf("unknown method: %v", err)
	}
}

func TestAutofillRoundTrip(t *testing.T) {
	srv, c := dial(t, prototest.Default())
	x := ctx(t)

	if _, err := c.AutofillOffer(x, proto.AutofillOffer{RequestID: "r1", Entries: []proto.AutofillEntry{
		{ID: "e1", Label: "example.com", Username: "alice@example.com"},
	}}); err != nil {
		t.Fatalf("autofill.offer %v", err)
	}
	if a, err := c.AutofillRespond(x, proto.AutofillResponse{RequestID: "r1", Username: "alice@example.com", Password: "s3cret", OTP: "123456"}); err != nil || !a.Answered {
		t.Fatalf("autofill.respond %+v %v", a, err)
	}
	if _, err := c.AutofillTake(x, proto.RequestRef{RequestID: "r1"}); !proto.IsCode(err, proto.CodeNothingPending) {
		t.Fatalf("autofill.take of nothing: %v", err)
	}
	if f, err := c.AutofillFill(x, proto.AutofillFill{Display: 0, EntryID: "e1"}); err != nil || !f.Filled {
		t.Fatalf("autofill.fill %+v %v", f, err)
	}
	if f, err := c.AutofillFill(x, proto.AutofillFill{Display: 0, EntryID: "nope"}); err != nil || f.Filled {
		t.Fatalf("autofill.fill unknown %+v %v", f, err)
	}
	if _, err := c.AutofillOffer(x, proto.AutofillOffer{Entries: []proto.AutofillEntry{}}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("autofill.offer without requestId: %v", err)
	}

	events := []struct {
		name string
		data any
	}{
		{proto.EventAutofillQuery, proto.AutofillQuery{RequestID: "r2", Package: "app.example", Signers: []string{"ab12"}, WebDomain: "example.com",
			Fields: []proto.AutofillField{{Hint: "username", Type: "text", Value: "alice"}, {Hint: "password", Type: "password"}}}},
		{proto.EventAutofillGet, proto.AutofillGet{RequestID: "r2", EntryID: "e1"}},
		{proto.EventAutofillCancel, proto.RequestRef{RequestID: "r2"}},
		{proto.EventAutofillDone, proto.AutofillDone{RequestID: "r2", EntryID: "e1", Reason: "no_value"}},
		{proto.EventAutofillSave, proto.AutofillSave{RequestID: "r3", Package: "app.example", Signers: []string{"ab12"}}},
	}
	sub := c.Subscribe(16, "autofill.*")
	for c.Connected() < 2 {
		time.Sleep(time.Millisecond)
	}
	for _, e := range events {
		srv.Emit(e.name, e.data)
	}
	for i, want := range events {
		select {
		case got := <-sub.C:
			if got.Name != want.name {
				t.Fatalf("event %d name %q, want %q", i, got.Name, want.name)
			}
			v, err := got.Typed()
			if err != nil {
				t.Fatalf("event %d typed %v", i, err)
			}
			switch want.name {
			case proto.EventAutofillQuery:
				q := v.(*proto.AutofillQuery)
				if q.RequestID != "r2" || len(q.Fields) != 2 || q.Fields[1].Hint != "password" {
					t.Fatalf("query %+v", q)
				}
			case proto.EventAutofillGet:
				g := v.(*proto.AutofillGet)
				if g.RequestID != "r2" || g.EntryID != "e1" {
					t.Fatalf("get %+v", g)
				}
			case proto.EventAutofillCancel:
				r := v.(*proto.RequestRef)
				if r.RequestID != "r2" {
					t.Fatalf("cancel %+v", r)
				}
			case proto.EventAutofillDone:
				d := v.(*proto.AutofillDone)
				if *d != want.data {
					t.Fatalf("done %+v", d)
				}
			}
		case <-x.Done():
			t.Fatalf("no %s", want.name)
		}
	}
}

func TestEventsFromOneConnection(t *testing.T) {
	srv, c := dial(t, prototest.Default())
	sub := c.Subscribe(16, proto.EventClipboardChanged)
	for c.Connected() < 2 {
		time.Sleep(time.Millisecond)
	}
	srv.Emit(proto.EventClipboardChanged, proto.Clip{Text: "a"})
	e := <-sub.C
	clip, err := proto.DecodeEvent[proto.Clip](e)
	if err != nil || clip.Text != "a" {
		t.Fatalf("%+v %v", clip, err)
	}
	time.Sleep(20 * time.Millisecond)
	if len(sub.C) != 0 {
		t.Fatal("an event broadcast to every connection must be delivered once")
	}
}

func TestReconnect(t *testing.T) {
	srv, c := dial(t, prototest.Default())
	hello := c.Subscribe(4, proto.EventHello)
	x := ctx(t)
	srv.Disconnect()
	select {
	case <-hello.C:
	case <-x.Done():
		t.Fatal("no hello after reconnecting")
	}
	if _, err := c.Ping(x); err != nil {
		t.Fatal(err)
	}
}

func TestVersionRefused(t *testing.T) {
	st := prototest.Default()
	st.Hello.Version = 2
	srv := prototest.New(st)
	defer srv.Close()
	_, err := proto.Dial(ctx(t), srv.Dialer(), proto.Options{})
	if !errors.Is(err, proto.ErrVersion) {
		t.Fatalf("err = %v, want ErrVersion", err)
	}
}

func TestCallTimeoutAndOrder(t *testing.T) {
	srv, c := dial(t, prototest.Default())
	release := make(chan struct{})
	srv.Handle("ui.views", func(*prototest.Call) (any, error) {
		<-release
		return proto.Text{Text: "late"}, nil
	})
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Lane(0).UiViews(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	var wg sync.WaitGroup
	wg.Add(1)
	var free error
	go func() {
		defer wg.Done()
		_, free = c.Lane(1).Ping(ctx(t))
	}()
	wg.Wait()
	if free != nil {
		t.Fatalf("a blocked lane must not block another: %v", free)
	}
	close(release)
	if p, err := c.Lane(0).Ping(ctx(t)); err != nil || p.Version != 1 {
		t.Fatalf("after the late reply: %+v %v", p, err)
	}
}

func TestConnOverPipe(t *testing.T) {
	srv := prototest.New(prototest.Default())
	defer srv.Close()
	a, b := net.Pipe()
	go srv.Serve(proto.SocketDevice, b)
	conn, err := proto.NewConn(ctx(t), a, proto.ConnOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if l, err := conn.DisplayList(ctx(t)); err != nil || len(l.Displays) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	conn.Close()
	if _, err := conn.Ping(ctx(t)); !errors.Is(err, proto.ErrClosed) {
		t.Fatalf("after close: %v", err)
	}
}

func TestHostileServer(t *testing.T) {
	for _, first := range []string{"not json\n", `{"event":"nothello","data":{}}` + "\n", strings.Repeat("x", 100) + "\n"} {
		a, b := net.Pipe()
		go func() {
			_, _ = b.Write([]byte(first))
			_, _ = io.Copy(io.Discard, b)
		}()
		_, err := proto.NewConn(ctx(t), a, proto.ConnOptions{MaxLine: 64})
		if err == nil {
			t.Fatalf("%q accepted", first)
		}
		b.Close()
	}
}

func TestAudio(t *testing.T) {
	st := prototest.Default()
	st.AudioPCM = []byte{1, 0, 2, 0, 3, 0, 4, 0}
	st.AudioPackets = [][]byte{{0xfc, 1}, {0xfc, 2, 3}}
	_, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeatureAudioOut) {
		t.Fatal("no audioOut")
	}
	pcm, err := c.OpenAudio(x, proto.AudioRequest{Format: proto.AudioPCM, SampleRate: 16000, Channels: 1})
	if err != nil || pcm.Header.Encoding != "s16le" || pcm.Header.SampleRate != 16000 || pcm.Header.Channels != 1 {
		t.Fatalf("pcm %+v %v", pcm, err)
	}
	got := make([]byte, len(st.AudioPCM))
	if _, err := io.ReadFull(pcm, got); err != nil || !bytes.Equal(got, st.AudioPCM) {
		t.Fatalf("pcm %v %v", got, err)
	}
	if _, err := pcm.NextPacket(); !errors.Is(err, proto.ErrInvalid) {
		t.Fatalf("packet from pcm: %v", err)
	}
	pcm.Close()
	opus, err := c.OpenAudio(x, proto.AudioRequest{Format: proto.AudioOpus})
	if err != nil || opus.Header.Channels != 2 || opus.Header.PreSkip != 312 || string(opus.Header.OpusHead[:8]) != "OpusHead" {
		t.Fatalf("opus %+v %v", opus, err)
	}
	for i, want := range st.AudioPackets {
		p, err := opus.NextPacket()
		if err != nil || !bytes.Equal(p.Data, want) || p.PTS != time.Duration(i)*20*time.Millisecond {
			t.Fatalf("packet %d %+v %v", i, p, err)
		}
	}
	opus.Close()
	if _, err := c.OpenAudio(x, proto.AudioRequest{Format: proto.AudioPCM, SampleRate: 44100}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("44100: %v", err)
	}
	if _, err := c.OpenAudio(x, proto.AudioRequest{Format: "aac"}); !errors.Is(err, proto.ErrInvalid) {
		t.Fatalf("aac: %v", err)
	}
}

type changing struct {
	io.Reader
	change func()
}

func (c changing) Read(p []byte) (int, error) {
	c.change()
	return c.Reader.Read(p)
}

func TestAnExpectedFileIsReplacedOnlyWhileItIsTheSame(t *testing.T) {
	_, c := dial(t, prototest.Default())
	x := ctx(t)
	put := func(text string) {
		t.Helper()
		if _, err := c.WriteFile(x, proto.FileWrite{Path: "/Download/a.txt", Size: int64(len(text))}, strings.NewReader(text)); err != nil {
			t.Fatal(err)
		}
	}
	put("first")
	was, err := c.FilesStat(x, proto.FilePath{Path: "/Download/a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	mine := proto.FileWrite{Path: "/Download/a.txt", Size: 4, Expect: &proto.FileExpect{Size: was.Size, Mtime: was.Mtime}}
	if _, err := c.WriteFile(x, mine, changing{strings.NewReader("mine"), func() { put("another") }}); !proto.IsCode(err, proto.CodeConflict) {
		t.Fatalf("changed while the bytes came: %v", err)
	}
	if _, err := c.WriteFile(x, mine, strings.NewReader("mine")); !proto.IsCode(err, proto.CodeConflict) {
		t.Fatalf("changed before: %v", err)
	}
	put("first")
	if _, err := c.WriteFile(x, mine, strings.NewReader("mine")); err != nil {
		t.Fatal(err)
	}
}
