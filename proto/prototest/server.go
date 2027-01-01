package prototest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/device/proto"
)

const (
	maxCalls   = 10000
	outbound   = 1024
	maxLine    = 32 << 20
	maxUploads = 16
	readyWait  = 60 * time.Second
)

type WebPage struct {
	proto.WebPage
	Content map[string]string
	Links   []proto.WebLink
	Images  []proto.WebImage
	Forms   []proto.WebForm
}

type State struct {
	Hello          proto.Hello
	Displays       []proto.Display
	Windows        []proto.Window
	Apps           []proto.App
	Packages       []proto.InstalledPackage
	Notifications  []proto.Notification
	Net            proto.NetState
	Pages          []WebPage
	Sessions       []proto.BrowserSession
	Fetched        map[string]proto.WebFetched
	Files          map[string][]byte
	UserFiles      map[int]map[string][]byte
	Saved          []proto.SavedFile
	Logs           []proto.LogEntry
	Clip           proto.Clip
	Visibility     []proto.ContactsVisibilityRule
	Device         proto.DeviceState
	Screen         []byte
	AudioPCM       []byte
	AudioPackets   [][]byte
	ReadyWait      time.Duration
	Permissions    []proto.AppPermissions
	Access         []proto.AppAccess
	Sizes          []proto.AppSize
	APKs           map[string][]APK
	Core           []string
	Storage        proto.DeviceStorage
	ImeSuppressed  bool
	Policy         *proto.PermissionPolicy
	Profiles       []proto.Profile
	Services       proto.ServicesState
	GoogleAccounts []proto.GoogleAccount
	Store          Store
	Autofill       Autofill
	A11y           proto.A11yMode
	Dexopt         proto.DexoptState
	Tasks          []proto.Task
	// Kept is what keeps an app open against apps.close, by package, or package@user in a clone.
	Kept map[string]string
}

type Call struct {
	Method string
	Params json.RawMessage
	after  []func()
}

func (c *Call) After(f func()) { c.after = append(c.after, f) }

func (c *Call) Decode(v any) error {
	if err := json.Unmarshal(c.Params, v); err != nil {
		return &proto.Error{Code: proto.CodeBadParams}
	}
	return nil
}

type Handler func(c *Call) (any, error)

type Server struct {
	mu         sync.Mutex
	st         State
	handlers   map[string]Handler
	conns      map[*conn]struct{}
	calls      []string
	uploads    map[string]proto.UploadEntry
	keyframes  int
	bitRate    int
	dnsOff     map[string]bool
	nextID     int
	closed     bool
	ready      chan struct{}
	subscribed []int
}

type conn struct {
	nc   net.Conn
	out  chan []byte
	done chan struct{}
	once sync.Once
}

func (s *Server) coverDNS() {
	n := &s.st.Net
	n.NewApps = "default"
	for i := range n.Apps {
		a := &n.Apps[i]
		a.DNS = n.DNS != nil && a.Route == "direct" && !s.dnsOff[a.Package]
		if a.UID == nil && (a.Route != "direct" && a.Route != n.Default.Route || a.Mitm && !n.Default.Mitm) {
			n.NewApps = "reject"
		}
	}
}

func (c *conn) send(v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	select {
	case <-c.done:
		return false
	case c.out <- append(b, '\n'):
		return true
	default:
		c.close()
		return false
	}
}

func (c *conn) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.nc.Close()
	})
}

func (c *conn) write() {
	for {
		select {
		case b := <-c.out:
			if _, err := c.nc.Write(b); err != nil {
				c.close()
				return
			}
		case <-c.done:
			return
		}
	}
}

func Default() State {
	return State{
		Hello: proto.Hello{Protocol: proto.Protocol, Version: proto.Version, Features: slices.Clone(proto.Features),
			Image: &proto.Image{Version: "test", Android: "16", SDK: 36}, Ready: true},
		Displays: []proto.Display{{ID: 0, Name: "Built-in Screen", Width: 1080, Height: 2400, DPI: 420, State: 2}},
		Windows: []proto.Window{{WindowID: 1, Display: 0, Type: "application", Bounds: [4]int{0, 0, 1080, 2400}, Package: "app.example", Focused: true,
			Nodes: []proto.Node{{Ref: "w1:0", NodeID: "w1:1", Role: "group", Bounds: [4]int{0, 0, 1080, 2400}, Package: "app.example", Children: []proto.Node{
				{Ref: "w1:0.0", NodeID: "w1:2", Role: "textbox", Name: "Message", Editable: true, Bounds: [4]int{40, 300, 1040, 420}, Package: "app.example"},
				{Ref: "w1:0.1", NodeID: "w1:3", Role: "button", Name: "Send", Text: "Send", Clickable: true, Bounds: [4]int{40, 460, 1040, 580}, Package: "app.example"},
			}}}}},
		Apps:     []proto.App{{Package: "app.example", Activity: "app.example.Main", Label: "Example"}},
		Packages: []proto.InstalledPackage{{Package: "app.example", VersionCode: 1, VersionName: "1.0", Splits: []string{}, Enabled: true}},
		Net: proto.NetState{Available: proto.NetAvailable{Redirect: true, TProxy: true, IPv6: true, DNS: true, Led: true, Timeout: true}, Helper: proto.NetHelper{Connected: true, Applied: true},
			Routes: []proto.Route{}, Default: proto.NetChoice{Route: "direct"}, NewApps: "default", Apps: []proto.NetApp{}, Degraded: []string{}},
		Pages: []WebPage{{WebPage: proto.WebPage{Page: "chrome_devtools_remote/T1", Kind: "chromium", Browser: "chrome_devtools_remote",
			Title: "Example", URL: "https://example.com/", Display: proto.Int(0)},
			Content: map[string]string{proto.WebMarkdown: "# Example\n", proto.WebText: "Example\n", proto.WebHTMLClean: "<h1>Example</h1>"},
			Links:   []proto.WebLink{{URL: "https://example.org/", Text: "More", Visible: true}}}},
		Files:  map[string][]byte{},
		Clip:   proto.Clip{Empty: true},
		Device: proto.DeviceState{Locales: "en-US", Timezone: "UTC", Hour24: true, WiFi: true, Style: "TONAL_SPOT", Ready: true},
	}
}

func New(st State) *Server {
	s := &Server{st: st, handlers: map[string]Handler{}, conns: map[*conn]struct{}{}, uploads: map[string]proto.UploadEntry{}, nextID: 2,
		ready: make(chan struct{})}
	if st.Hello.Ready {
		close(s.ready)
	}
	if s.st.Files == nil {
		s.st.Files = map[string][]byte{}
	}
	s.builtin()
	s.manage()
	s.services()
	s.store()
	s.autofill()
	s.a11y()
	return s
}

func (s *Server) Handle(method string, h Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[method] = h
}

func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Server) Update(f func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.st)
}

func (s *Server) ScreenBitRate() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bitRate
}

func (s *Server) Keyframes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keyframes
}

func (s *Server) Emit(name string, data any) {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.send(map[string]any{"event": name, "data": data})
	}
}

func (s *Server) PostNotification(n proto.Notification) {
	s.mu.Lock()
	if i := slices.IndexFunc(s.st.Notifications, func(x proto.Notification) bool { return x.Key == n.Key }); i >= 0 {
		s.st.Notifications[i] = n
	} else {
		s.st.Notifications = append(s.st.Notifications, n)
	}
	s.mu.Unlock()
	s.Emit(proto.EventNotificationPosted, n)
}

func (s *Server) SetReady() {
	s.mu.Lock()
	if s.st.Hello.Ready {
		s.mu.Unlock()
		return
	}
	s.st.Hello.Ready = true
	s.st.Device.Ready = true
	close(s.ready)
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.send(map[string]any{"event": proto.EventDeviceReady, "data": struct{}{}})
	}
	s.mu.Unlock()
}

func waitsForReady(method string) bool {
	for _, p := range []string{"apps.", "packages.", "contacts.", "calendar.", "profiles.", "accounts.", "store."} {
		if strings.HasPrefix(method, p) {
			return true
		}
	}
	return method == "display.launch" || method == "services.configure"
}

func (s *Server) awaitReady() error {
	s.mu.Lock()
	wait := s.st.ReadyWait
	s.mu.Unlock()
	if wait <= 0 {
		wait = readyWait
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-s.ready:
		return nil
	case <-t.C:
		return &proto.Error{Code: proto.CodeNotReady}
	}
}

func (s *Server) Disconnect() {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.Disconnect()
}

func (s *Server) Dialer() proto.Dialer {
	return proto.DialerFunc(func(ctx context.Context, socket string) (net.Conn, error) {
		s.mu.Lock()
		closed := s.closed
		s.mu.Unlock()
		if closed {
			return nil, proto.ErrClosed
		}
		a, b := net.Pipe()
		go s.Serve(socket, b)
		return a, nil
	})
}

func (s *Server) Serve(socket string, nc net.Conn) {
	defer nc.Close()
	switch socket {
	case proto.SocketDevice:
		s.serveControl(nc)
	case proto.SocketPackages:
		s.serveUpload(nc)
	case proto.SocketFiles:
		s.serveFiles(nc)
	case proto.SocketScreen:
		s.serveScreen(nc)
	case proto.SocketLogs:
		s.serveLogs(nc)
	case proto.SocketAudio:
		s.serveAudio(nc)
	}
}

func (s *Server) serveControl(nc net.Conn) {
	c := &conn{nc: nc, out: make(chan []byte, outbound), done: make(chan struct{})}
	go c.write()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		c.close()
	}()
	s.mu.Lock()
	ok := c.send(map[string]any{"event": "hello", "data": s.st.Hello})
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	if !ok {
		return
	}
	br := bufio.NewReaderSize(nc, 1<<16)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil || len(line) > maxLine {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			As     string          `json:"as"`
		}
		if json.Unmarshal(line, &req) != nil {
			c.send(map[string]any{"ok": false, "error": map[string]string{"code": proto.CodeBadRequest, "message": "not a JSON object"}})
			continue
		}
		if len(req.Params) == 0 || string(req.Params) == "null" {
			req.Params = json.RawMessage("{}")
		}
		call := &Call{Method: req.Method, Params: req.Params}
		s.mu.Lock()
		if len(s.calls) < maxCalls {
			s.calls = append(s.calls, req.Method)
		}
		h := s.handlers[req.Method]
		s.mu.Unlock()
		var res any
		if h == nil {
			err = &proto.Error{Code: proto.CodeUnknownMethod}
		} else if s.readingOff(req.Method, req.As != "", req.Params) {
			err = &proto.Error{Code: proto.CodeReadingOff}
		} else if waitsForReady(req.Method) {
			if err = s.awaitReady(); err == nil {
				res, err = h(call)
			}
		} else {
			res, err = h(call)
		}
		if err != nil {
			code := proto.Code(err)
			if code == "" {
				code = proto.CodeInternal
			}
			c.send(map[string]any{"id": req.ID, "ok": false, "error": map[string]string{"code": code, "message": code}})
		} else {
			if res == nil {
				res = struct{}{}
			}
			c.send(map[string]any{"id": req.ID, "ok": true, "result": res})
		}
		for _, f := range call.after {
			f()
		}
	}
}

func reply(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func refuse(w io.Writer, code string) {
	_ = reply(w, map[string]any{"ok": false, "error": map[string]string{"code": code, "message": code}})
}

func (s *Server) serveUpload(nc net.Conn) {
	br := bufio.NewReader(nc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var op struct {
		Op string `json:"op"`
	}
	if json.Unmarshal(line, &op) == nil && op.Op == "export" {
		s.serveExport(nc, line)
		return
	}
	var h proto.UploadHeader
	if (op.Op != "" && op.Op != "upload") || json.Unmarshal(line, &h) != nil || h.Validate() != nil {
		refuse(nc, proto.CodeBadParams)
		return
	}
	s.mu.Lock()
	full := len(s.uploads) >= maxUploads
	s.mu.Unlock()
	if full {
		refuse(nc, proto.CodeBusy)
		return
	}
	if reply(nc, map[string]bool{"ok": true}) != nil {
		return
	}
	sum := sha256.New()
	if n, err := io.CopyN(sum, br, h.Size); err != nil || n != h.Size {
		return
	}
	s.mu.Lock()
	s.uploads[h.ID] = proto.UploadEntry{ID: h.ID, Name: h.Name, Size: h.Size, Complete: true}
	s.mu.Unlock()
	_ = reply(nc, map[string]any{"ok": true, "id": h.ID, "size": h.Size, "sha256": hex.EncodeToString(sum.Sum(nil))})
}

func brief(ns []proto.Node) []proto.Node {
	out := slices.Clone(ns)
	for i := range out {
		out[i].NodeID, out[i].NodeSemantics, out[i].Children = "", proto.NodeSemantics{}, brief(out[i].Children)
	}
	return out
}

func clean(p string) (string, bool) {
	if p == "" || strings.Contains(p, "..") {
		return "", false
	}
	c := path.Clean("/" + p)
	if strings.HasPrefix(c, "/Android/data") || strings.HasPrefix(c, "/Android/obb") {
		return "", false
	}
	return c, true
}

func (s *Server) serveFiles(nc net.Conn) {
	br := bufio.NewReader(nc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var h struct {
		Op     string `json:"op"`
		User   int    `json:"user"`
		Path   string `json:"path"`
		Offset int64  `json:"offset"`
		Size   *int64 `json:"size"`

		Expect *proto.FileExpect `json:"expect"`
	}
	if json.Unmarshal(line, &h) != nil {
		refuse(nc, proto.CodeBadParams)
		return
	}
	p, ok := clean(h.Path)
	if !ok {
		refuse(nc, proto.CodeRejected)
		return
	}
	s.mu.Lock()
	files, err := s.files(h.User)
	s.mu.Unlock()
	if err != nil {
		refuse(nc, proto.CodeNotFound)
		return
	}
	switch h.Op {
	case "read":
		s.mu.Lock()
		data, ok := files[p]
		s.mu.Unlock()
		if !ok {
			refuse(nc, proto.CodeNotFound)
			return
		}
		if h.Offset < 0 || h.Offset > int64(len(data)) {
			refuse(nc, proto.CodeBadParams)
			return
		}
		part := data[h.Offset:]
		if h.Size != nil && *h.Size < int64(len(part)) {
			part = part[:*h.Size]
		}
		if reply(nc, map[string]any{"ok": true, "size": len(part), "total": len(data), "offset": h.Offset}) == nil {
			_, _ = nc.Write(part)
		}
	case "write":
		if h.Size == nil || *h.Size < 0 {
			refuse(nc, proto.CodeBadParams)
			return
		}
		same := func() bool {
			data, ok := files[p]
			return h.Expect == nil || ok && *h.Expect == proto.FileExpect{Size: int64(len(data))}
		}
		s.mu.Lock()
		ok := same()
		s.mu.Unlock()
		if !ok {
			refuse(nc, proto.CodeConflict)
			return
		}
		if reply(nc, map[string]bool{"ok": true}) != nil {
			return
		}
		var buf bytes.Buffer
		if n, err := io.CopyN(&buf, br, *h.Size); err != nil || n != *h.Size {
			return
		}
		s.mu.Lock()
		if !same() {
			s.mu.Unlock()
			refuse(nc, proto.CodeConflict)
			return
		}
		old := files[p]
		data := buf.Bytes()
		if h.Offset > 0 && h.Offset <= int64(len(old)) {
			data = append(slices.Clone(old[:h.Offset]), data...)
			if rest := h.Offset + int64(buf.Len()); rest < int64(len(old)) {
				data = append(data, old[rest:]...)
			}
		}
		files[p] = data
		s.mu.Unlock()
		if slices.Contains(s.State().Hello.Features, proto.FeatureFilesSaved) {
			s.announce(proto.SavedFile{User: h.User, Kind: proto.SavedByApp, Path: p, Size: int64(len(data)), Own: true})
		}
		sum := sha256.Sum256(buf.Bytes())
		_ = reply(nc, map[string]any{"ok": true, "user": h.User, "path": p, "size": buf.Len(), "total": len(data), "sha256": hex.EncodeToString(sum[:])})
	default:
		refuse(nc, proto.CodeBadParams)
	}
}

// files needs s.mu.
func (s *Server) files(user int) (map[string][]byte, error) {
	if user == 0 {
		return s.st.Files, nil
	}
	if !slices.ContainsFunc(s.st.Profiles, func(p proto.Profile) bool { return p.User == user }) {
		return nil, notFound()
	}
	if s.st.UserFiles == nil {
		s.st.UserFiles = map[int]map[string][]byte{}
	}
	if s.st.UserFiles[user] == nil {
		s.st.UserFiles[user] = map[string][]byte{}
	}
	return s.st.UserFiles[user], nil
}

// SaveFile puts a file on the shared storage as an app would and announces it. The ID, the size and a missing time are filled in.
func (s *Server) SaveFile(f proto.SavedFile, data []byte) (proto.SavedFile, error) {
	s.mu.Lock()
	files, err := s.files(f.User)
	if err == nil {
		files[f.Path] = slices.Clone(data)
	}
	s.mu.Unlock()
	if err != nil {
		return f, err
	}
	f.Size = int64(len(data))
	return s.announce(f), nil
}

func (s *Server) announce(f proto.SavedFile) proto.SavedFile {
	f = s.RecordFile(f)
	s.Emit(proto.EventFilesSaved, proto.FilesSaved{Files: []proto.SavedFile{f}, Last: f.ID})
	return f
}

// RecordFile adds to what files.recent answers without an event, as for a file saved while the client was away.
func (s *Server) RecordFile(f proto.SavedFile) proto.SavedFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	f.ID = 1
	if n := len(s.st.Saved); n > 0 {
		f.ID = s.st.Saved[n-1].ID + 1
	}
	if f.Time == 0 {
		f.Time = time.Now().UnixMilli()
	}
	s.st.Saved = append(s.st.Saved, f)
	return f
}

func (s *Server) serveScreen(nc net.Conn) {
	br := bufio.NewReader(nc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req proto.ScreenRequest
	if json.Unmarshal(line, &req) != nil {
		refuse(nc, proto.CodeBadParams)
		return
	}
	s.mu.Lock()
	d, ok := s.display(req.Display)
	data := slices.Clone(s.st.Screen)
	s.mu.Unlock()
	if !ok {
		refuse(nc, proto.CodeNotFound)
		return
	}
	if req.Framing != "" && req.Framing != proto.FramingLength {
		refuse(nc, proto.CodeBadParams)
		return
	}
	w, h := scale(d.Width, d.Height, req.MaxSize)
	head := map[string]any{"ok": true, "width": w &^ 7, "height": h &^ 7, "codec": "h264", "format": "annexb", "display": req.Display}
	if req.Framing != "" {
		head["framing"] = req.Framing
		data = append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...)
	}
	if reply(nc, head) != nil {
		return
	}
	go func() { _, _ = nc.Write(data) }()
	for {
		l, err := br.ReadBytes('\n')
		if err != nil {
			return
		}
		var k struct {
			Keyframe bool `json:"keyframe"`
			BitRate  int  `json:"bitRate"`
		}
		if json.Unmarshal(l, &k) != nil {
			continue
		}
		s.mu.Lock()
		if k.Keyframe {
			s.keyframes++
		}
		if k.BitRate >= 100_000 && k.BitRate <= 100_000_000 {
			s.bitRate = k.BitRate
		}
		s.mu.Unlock()
	}
}

func (s *Server) serveLogs(nc net.Conn) {
	br := bufio.NewReader(nc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var f proto.LogFollow
	if json.Unmarshal(line, &f) != nil {
		refuse(nc, proto.CodeBadParams)
		return
	}
	if reply(nc, map[string]bool{"ok": true}) != nil {
		return
	}
	s.mu.Lock()
	entries := filterLogs(s.st.Logs, f.LogFilter, 0)
	s.mu.Unlock()
	for _, e := range entries {
		if reply(nc, e) != nil {
			return
		}
	}
	_, _ = io.Copy(io.Discard, br)
}

func filterLogs(all []proto.LogEntry, f proto.LogFilter, limit int) []proto.LogEntry {
	levels := "VDIWEF"
	min := strings.Index(levels, f.Level)
	out := []proto.LogEntry{}
	for _, e := range all {
		if f.PID != 0 && e.PID != f.PID || f.UID != nil && e.UID != *f.UID || f.Since > 0 && e.Time < f.Since ||
			f.Tag != "" && e.Tag != f.Tag || len(f.Tags) > 0 && !slices.Contains(f.Tags, e.Tag) ||
			min > 0 && strings.Index(levels, e.Level) < min {
			continue
		}
		out = append(out, e)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (s *Server) display(id int) (proto.Display, bool) {
	for _, d := range s.st.Displays {
		if d.ID == id {
			return d, true
		}
	}
	return proto.Display{}, false
}

func scale(w, h, maxSize int) (int, int) {
	m := max(w, h)
	if maxSize <= 0 || m <= maxSize {
		return w, h
	}
	return max(16, w*maxSize/m), max(16, h*maxSize/m)
}

func Frame(w, h, seed int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	c := color.NRGBA{R: uint8(seed * 40), G: uint8(120 + seed*7), B: 200, A: 255}
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func bad() error      { return &proto.Error{Code: proto.CodeBadParams} }
func notFound() error { return &proto.Error{Code: proto.CodeNotFound} }

func dirExists(files map[string][]byte, dir string) bool {
	if dir == "/" {
		return true
	}
	for p := range files {
		if strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

func listDir(files map[string][]byte, dir string) []proto.FileEntry {
	seen := map[string]proto.FileEntry{}
	prefix := strings.TrimSuffix(dir, "/") + "/"
	for p, data := range files {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		name, _, nested := strings.Cut(rest, "/")
		if name == "" {
			continue
		}
		if nested {
			seen[name] = proto.FileEntry{Name: name, Type: "dir"}
		} else if rest != ".dir" {
			seen[name] = proto.FileEntry{Name: name, Type: "file", Size: int64(len(data))}
		}
	}
	out := make([]proto.FileEntry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) builtin() {
	h := s.handlers
	h["ping"] = func(*Call) (any, error) { return proto.Ping{Version: proto.Version}, nil }
	h["display.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return proto.Displays{Displays: slices.Clone(s.st.Displays)}, nil
	}
	h["display.create"] = func(c *Call) (any, error) {
		var p proto.DisplayCreate
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.st.Displays) >= 9 {
			return nil, &proto.Error{Code: proto.CodeBusy}
		}
		d := proto.Display{ID: s.nextID, Name: fmt.Sprintf("popcan-%d", s.nextID-1), Width: or(p.Width, 1080), Height: or(p.Height, 2400), DPI: or(p.DPI, 420), State: 2, Popcan: true}
		if p.Name != "" {
			d.Name = p.Name
		}
		s.nextID++
		s.st.Displays = append(s.st.Displays, d)
		return d, nil
	}
	h["display.remove"] = func(c *Call) (any, error) {
		var p proto.DisplayRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Displays, func(d proto.Display) bool { return d.ID == p.ID && d.Popcan })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Displays = slices.Delete(s.st.Displays, i, i+1)
		return nil, nil
	}
	h["display.screenshot"] = func(c *Call) (any, error) {
		var p proto.Screenshot
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Format != "" && p.Format != "png" && p.Format != "jpeg" {
			return nil, bad()
		}
		s.mu.Lock()
		d, ok := s.display(p.ID)
		s.mu.Unlock()
		if !ok {
			return nil, notFound()
		}
		w, hh := scale(d.Width, d.Height, p.MaxSide)
		r := proto.ScreenshotResult{ID: p.ID, Width: w, Height: hh, Format: "png", PNG: Frame(w, hh, p.ID)}
		if p.Format == "jpeg" {
			r.Format, r.JPEG, r.PNG = "jpeg", r.PNG, nil
		}
		return r, nil
	}
	h["display.launch"] = func(c *Call) (any, error) {
		var p proto.DisplayLaunch
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		_, ok := s.display(p.Display)
		s.mu.Unlock()
		if !ok {
			return nil, notFound()
		}
		if p.URI != "" {
			if !strings.Contains(p.URI, ":") {
				return nil, bad()
			}
			if p.Package == "" || p.User == 0 {
				return proto.DisplayLaunched{Component: "org.chromium.chrome/.Main"}, nil
			}
		}
		return proto.DisplayLaunched{Component: p.Package + "/.Main", User: p.User}, nil
	}
	h["apps.launch"] = func(c *Call) (any, error) {
		var p proto.AppLaunch
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		return proto.AppLaunched{Component: p.Package + "/.Main", Package: p.Package, Display: p.Display, User: p.User}, nil
	}
	h["apps.list"] = func(c *Call) (any, error) {
		var p proto.AppsList
		if len(c.Params) > 0 {
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		p.User = s.user(p.User)
		apps := slices.Clone(s.st.Apps)
		if p.User != 0 {
			apps = append([]proto.App{}, slices.DeleteFunc(apps, func(a proto.App) bool { _, ok := s.installed(a.Package, p.User); return !ok })...)
		}
		return proto.Apps{Apps: apps, User: p.User}, nil
	}
	h["apps.stop"] = func(c *Call) (any, error) {
		var p proto.PackageRef
		err := c.Decode(&p)
		return p, err
	}
	h["apps.freeze"] = func(c *Call) (any, error) {
		var p proto.AppFreeze
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Package == "" {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		frozen := true
		if p.Frozen != nil {
			frozen = *p.Frozen
		}
		return proto.AppFrozen{Package: p.Package, User: p.User, Frozen: frozen, PIDs: []int{}}, nil
	}
	h["apps.close"] = func(c *Call) (any, error) {
		var p proto.AppClose
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.closeApp(p)
	}
	h["tasks.list"] = func(c *Call) (any, error) {
		var p proto.TasksList
		if c.Params != nil {
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := append([]proto.Task{}, s.st.Tasks...)
		if p.Display != nil {
			out = slices.DeleteFunc(out, func(t proto.Task) bool { return t.Display != *p.Display })
		}
		return proto.Tasks{Tasks: out}, nil
	}
	h["profiles.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		ps := slices.Clone(s.st.Profiles)
		if len(ps) == 0 {
			ps = []proto.Profile{{User: 0, Type: "owner", Name: "Owner", Running: true, Storage: true}}
		}
		return proto.Profiles{Profiles: ps}, nil
	}
	h["profiles.ensure"] = func(c *Call) (any, error) {
		var p proto.ProfileEnsure
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(s.st.Profiles) == 0 {
			s.st.Profiles = []proto.Profile{{User: 0, Type: "owner", Name: "Owner", Running: true, Storage: true}}
		}
		if p.User > 0 {
			for _, pr := range s.st.Profiles {
				if pr.User == p.User {
					pr.Created = false
					return pr, nil
				}
			}
			return nil, notFound()
		}
		if p.Name != "" && !p.Fresh {
			for _, pr := range s.st.Profiles {
				if pr.User > 0 && pr.Name == p.Name {
					pr.Created = false
					return pr, nil
				}
			}
		}
		next := 10
		for _, pr := range s.st.Profiles {
			if pr.User >= next {
				next = pr.User + 1
			}
		}
		name := p.Name
		if name == "" {
			name = fmt.Sprintf("clone-%d", next)
		}
		created := proto.Profile{User: next, Type: "clone", Name: name, Running: true, Storage: true, Created: true}
		s.forgetUser(next)
		s.st.Profiles = append(s.st.Profiles, created)
		return created, nil
	}
	h["profiles.remove"] = func(c *Call) (any, error) {
		var p proto.ProfileRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.User <= 0 {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Profiles, func(pr proto.Profile) bool { return pr.User == p.User })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Profiles = slices.Delete(s.st.Profiles, i, i+1)
		s.forgetUser(p.User)
		return proto.ProfileRemoved{User: p.User, Removed: true}, nil
	}
	h["profiles.install"] = func(c *Call) (any, error) {
		var p proto.ProfileInstall
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Package == "" || p.User <= 0 {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		return proto.ProfileInstalled{Package: p.Package, User: p.User}, nil
	}
	for _, m := range []string{"input.tap", "input.swipe", "input.touch", "input.key"} {
		h[m] = func(c *Call) (any, error) {
			var p struct {
				Wait *bool `json:"wait"`
			}
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if p.Wait != nil && !*p.Wait {
				return proto.Queued{Queued: true}, nil
			}
			return nil, nil
		}
	}
	h["ui.tree"] = func(c *Call) (any, error) {
		var p proto.UITree
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		ws := []proto.Window{}
		for _, w := range s.st.Windows {
			if p.Display == nil || *p.Display == w.Display {
				if p.Brief {
					w.Nodes = brief(w.Nodes)
				}
				ws = append(ws, w)
			}
		}
		return proto.Tree{Windows: ws}, nil
	}
	h["ui.find"] = func(c *Call) (any, error) {
		var p proto.UIFind
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		return proto.Matches{Matches: s.find(p.Selector, or(p.Limit, 20))}, nil
	}
	h["ui.act"] = func(c *Call) (any, error) {
		var p proto.UIAct
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		ref := p.Ref
		if p.NodeID != "" {
			if ref = s.byNodeID(p.NodeID); ref == "" {
				return nil, notFound()
			}
			return proto.UIActed{Ref: ref, NodeID: p.NodeID, Via: "accessibility"}, nil
		}
		if ref == "" {
			m := s.find(p.Selector, 1)
			if len(m) == 0 {
				return nil, &proto.Error{Code: proto.CodeTimeout}
			}
			ref = m[0].Ref
		} else if !s.byRef(ref) {
			return nil, notFound()
		}
		return proto.UIActed{Ref: ref, Via: "accessibility"}, nil
	}
	h["ui.wait"] = func(c *Call) (any, error) {
		var p proto.UIWait
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		m := s.find(p.Selector, 1)
		switch {
		case p.Gone && len(m) == 0:
			return proto.UIWaited{}, nil
		case !p.Gone && len(m) > 0:
			return proto.UIWaited{Match: &m[0]}, nil
		}
		return nil, &proto.Error{Code: proto.CodeTimeout}
	}
	h["packages.list"] = func(c *Call) (any, error) {
		var p proto.PackagesList
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []proto.InstalledPackage{}
		for _, x := range s.st.Packages {
			users := packageUsers(x)
			if !p.AllUsers && !slices.Contains(users, 0) {
				continue
			}
			x.Users = nil
			if p.AllUsers {
				x.Users = users
			}
			if !p.AllUsers || !s.st.Hello.Has(proto.FeatureAppUsers) {
				x.DisabledUsers = nil
			}
			out = append(out, x)
		}
		return proto.InstalledPackages{Packages: out}, nil
	}
	h["packages.uploads"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []proto.UploadEntry{}
		for _, u := range s.uploads {
			out = append(out, u)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return proto.UploadEntries{Uploads: out}, nil
	}
	h["packages.dexopt"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.st.Dexopt.Running {
			s.st.Dexopt = proto.DexoptState{Running: true, StartedAt: time.Now().UnixMilli()}
		}
		return proto.DexoptStarted{Started: true, DexoptState: s.st.Dexopt}, nil
	}
	h["packages.dexopt.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Dexopt, nil
	}
	h["packages.dexopt.cancel"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if d := &s.st.Dexopt; d.Running {
			d.Running, d.EndedAt, d.Result = false, time.Now().UnixMilli(), proto.DexoptCancelled
		}
		return s.st.Dexopt, nil
	}
	h["packages.discard"] = func(c *Call) (any, error) {
		var p proto.UploadRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.uploads[p.Upload]; !ok {
			return nil, notFound()
		}
		delete(s.uploads, p.Upload)
		return p, nil
	}
	h["packages.install"] = func(c *Call) (any, error) {
		var p proto.InstallRequest
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		ids := p.Uploads
		if p.Upload != "" {
			ids = append([]string{p.Upload}, ids...)
		}
		if len(ids) == 0 {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range ids {
			if _, ok := s.uploads[id]; !ok {
				return nil, notFound()
			}
		}
		pkg := "app.uploaded." + strings.ToLower(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, ids[0]))
		for _, id := range ids {
			delete(s.uploads, id)
		}
		if !slices.ContainsFunc(s.st.Packages, func(x proto.InstalledPackage) bool { return x.Package == pkg }) {
			s.st.Packages = append(s.st.Packages, proto.InstalledPackage{Package: pkg, VersionCode: 1, Splits: []string{}, Enabled: true})
		}
		c.After(func() {
			s.Emit(proto.EventPackagesInstalled, proto.PackagesInstalled{ID: ids[0], Package: pkg, Format: "apk", VersionCode: 1, Splits: []string{}})
		})
		return proto.InstallQueued{ID: ids[0]}, nil
	}
	h["packages.uninstall"] = func(c *Call) (any, error) {
		var p proto.Uninstall
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Packages, func(x proto.InstalledPackage) bool { return x.Package == p.Package })
		if i < 0 {
			return nil, notFound()
		}
		users := packageUsers(s.st.Packages[i])
		at := slices.Index(users, p.User)
		if at < 0 {
			return nil, notFound()
		}
		if users = slices.Delete(users, at, at+1); len(users) == 0 || p.User == 0 {
			s.st.Packages = slices.Delete(s.st.Packages, i, i+1)
		} else {
			s.st.Packages[i].Users = users
		}
		return proto.Uninstalled{Package: p.Package, KeptData: p.KeepData, User: p.User}, nil
	}
	h["notifications.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return proto.Notifications{Notifications: slices.Clone(s.st.Notifications)}, nil
	}
	removeNotification := func(c *Call, reason int) (any, error) {
		var p proto.NotificationDismiss
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.All && reason == 2 {
			s.st.Notifications = slices.DeleteFunc(s.st.Notifications, func(n proto.Notification) bool {
				gone := n.User == p.User && n.Clearable
				if gone {
					c.After(func() {
						s.Emit(proto.EventNotificationRemoved, proto.NotificationRemoved{Key: n.Key, User: n.User, Reason: 3})
					})
				}
				return gone
			})
			return nil, nil
		}
		i := slices.IndexFunc(s.st.Notifications, func(n proto.Notification) bool { return n.Key == p.Key && n.User == p.User })
		if i < 0 {
			return nil, notFound()
		}
		s.st.Notifications = slices.Delete(s.st.Notifications, i, i+1)
		c.After(func() {
			s.Emit(proto.EventNotificationRemoved, proto.NotificationRemoved{Key: p.Key, User: p.User, Reason: reason})
		})
		return nil, nil
	}
	h["notifications.open"] = func(c *Call) (any, error) { return removeNotification(c, 1) }
	h["notifications.dismiss"] = func(c *Call) (any, error) { return removeNotification(c, 2) }
	h["net.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Net, nil
	}
	h["net.apps.set"] = func(c *Call) (any, error) {
		var p proto.NetAppsSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		for _, a := range p.Apps {
			if a.Package == "" && a.UID == nil {
				s.mu.Unlock()
				return nil, bad()
			}
			i := slices.IndexFunc(s.st.Net.Apps, func(x proto.NetApp) bool { return a.Package != "" && x.Package == a.Package })
			if i < 0 {
				s.st.Net.Apps = append(s.st.Net.Apps, proto.NetApp{Package: a.Package, UID: a.UID, Route: s.st.Net.Default.Route})
				i = len(s.st.Net.Apps) - 1
			}
			e := &s.st.Net.Apps[i]
			if a.Route.Valid {
				e.Route = a.Route.Value
				if a.Route.Null {
					e.Route = s.st.Net.Default.Route
				}
			}
			if a.Mitm.Valid {
				e.Mitm = a.Mitm.Value && !a.Mitm.Null
			}
			if a.DNS.Valid {
				if s.dnsOff == nil {
					s.dnsOff = map[string]bool{}
				}
				s.dnsOff[e.Package] = !a.DNS.Null && !a.DNS.Value
			}
		}
		s.coverDNS()
		st := s.st.Net
		s.mu.Unlock()
		c.After(func() { s.Emit(proto.EventNetChanged, st) })
		return st, nil
	}
	h["net.reset"] = func(c *Call) (any, error) {
		s.mu.Lock()
		s.st.Net.Routes, s.st.Net.Apps, s.st.Net.Mitm, s.st.Net.DNS = []proto.Route{}, []proto.NetApp{}, nil, nil
		s.dnsOff = nil
		s.st.Net.Default = proto.NetChoice{Route: "direct"}
		s.coverDNS()
		st := s.st.Net
		s.mu.Unlock()
		c.After(func() { s.Emit(proto.EventNetChanged, st) })
		return st, nil
	}
	h["net.dns.set"] = func(c *Call) (any, error) {
		var p proto.NetDNSSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if !p.Port.Valid || (!p.Port.Null && (p.Port.Value < 1 || p.Port.Value > 65535)) {
			return nil, bad()
		}
		s.mu.Lock()
		if !p.Port.Null && !s.st.Net.Available.DNS {
			s.mu.Unlock()
			return nil, &proto.Error{Code: proto.CodeUnsupported, Message: "no dns steering"}
		}
		s.st.Net.DNS = nil
		if !p.Port.Null {
			s.st.Net.DNS = &proto.NetDNS{Port: p.Port.Value, All: p.All.Valid && !p.All.Null && p.All.Value}
		}
		s.coverDNS()
		st := s.st.Net
		s.mu.Unlock()
		c.After(func() { s.Emit(proto.EventNetChanged, st) })
		return st, nil
	}
	h["device.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Device, nil
	}
	h["clipboard.get"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.st.Clip, nil
	}
	h["clipboard.set"] = func(c *Call) (any, error) {
		var p proto.ClipSet
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		clip := proto.Clip{MimeTypes: []string{"text/plain"}, Label: or2(p.Label, "Popcan"), Text: p.Text, HTML: p.HTML, Sensitive: p.Sensitive, Source: "set"}
		s.mu.Lock()
		s.st.Clip = clip
		s.mu.Unlock()
		c.After(func() { s.Emit(proto.EventClipboardChanged, clip) })
		return clip, nil
	}
	h["contacts.visibility.set"] = func(c *Call) (any, error) {
		var p proto.ContactsVisibility
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Package == "" || !strings.Contains(p.Package, ".") {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		rule := proto.ContactsVisibilityRule{Package: p.Package, Mode: p.Mode, Installed: true}
		switch p.Mode {
		case proto.VisibilityAll, proto.VisibilityNone:
			if len(p.Contacts) > 0 || len(p.Groups) > 0 {
				return nil, &proto.Error{Code: proto.CodeBadParams}
			}
		case proto.VisibilitySome:
			rule.Contacts, rule.Groups = or3(p.Contacts), or3(p.Groups)
		default:
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		created := 0
		for _, r := range s.st.Visibility {
			if r.Package == p.Package && r.Created != nil && !p.ForgetCreated {
				created = *r.Created
			}
		}
		if p.Mode != proto.VisibilityAll {
			rule.Created = &created
		}
		s.st.Visibility = slices.DeleteFunc(s.st.Visibility, func(r proto.ContactsVisibilityRule) bool { return r.Package == p.Package })
		if p.Mode != proto.VisibilityAll {
			s.st.Visibility = append(s.st.Visibility, rule)
			sort.Slice(s.st.Visibility, func(i, j int) bool { return s.st.Visibility[i].Package < s.st.Visibility[j].Package })
		}
		return rule, nil
	}
	h["contacts.visibility.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return proto.ContactsVisibilityList{Apps: append([]proto.ContactsVisibilityRule{}, s.st.Visibility...), Ready: true}, nil
	}
	h["files.list"] = func(c *Call) (any, error) {
		var p proto.FilesList
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		dir, ok := clean(or2(p.Path, "/"))
		if !ok {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files, err := s.files(p.User)
		if err != nil {
			return nil, err
		}
		all := listDir(files, dir)
		total := len(all)
		all = all[min(p.Offset, total):]
		all = all[:min(len(all), or(p.Limit, 500))]
		return proto.FileListing{User: p.User, Path: dir, Entries: all, Total: total}, nil
	}
	h["files.stat"] = func(c *Call) (any, error) {
		var p proto.FilePath
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		fp, ok := clean(p.Path)
		if !ok {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files, err := s.files(p.User)
		if err != nil {
			return nil, err
		}
		if data, ok := files[fp]; ok {
			return proto.FileEntry{Path: fp, Type: "file", Size: int64(len(data))}, nil
		}
		if dirExists(files, fp) {
			return proto.FileEntry{Path: fp, Type: "dir"}, nil
		}
		return nil, notFound()
	}
	h["files.mkdir"] = func(c *Call) (any, error) {
		var p proto.FilePath
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		fp, ok := clean(p.Path)
		if !ok {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files, err := s.files(p.User)
		if err != nil {
			return nil, err
		}
		if dirExists(files, fp) {
			return proto.FileMkdir{User: p.User, Path: fp}, nil
		}
		files[fp+"/.dir"] = nil
		return proto.FileMkdir{User: p.User, Path: fp, Created: true}, nil
	}
	h["files.move"] = func(c *Call) (any, error) {
		var p proto.FileMove
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		from, ok1 := clean(p.From)
		to, ok2 := clean(p.To)
		if !ok1 || !ok2 {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files, err := s.files(p.User)
		if err != nil {
			return nil, err
		}
		data, ok := files[from]
		if !ok {
			return nil, notFound()
		}
		if _, exists := files[to]; exists && !p.Overwrite {
			return nil, &proto.Error{Code: proto.CodeConflict}
		}
		delete(files, from)
		files[to] = data
		return proto.FileMove{User: p.User, From: from, To: to}, nil
	}
	h["files.delete"] = func(c *Call) (any, error) {
		var p proto.FileDelete
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		fp, ok := clean(p.Path)
		if !ok {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files, err := s.files(p.User)
		if err != nil {
			return nil, err
		}
		if _, ok := files[fp]; ok {
			delete(files, fp)
			return proto.FileDeleted{User: p.User, Path: fp, Deleted: 1}, nil
		}
		n := 0
		for k := range files {
			if strings.HasPrefix(k, fp+"/") {
				if !p.Recursive && !strings.HasSuffix(k, "/.dir") {
					return nil, &proto.Error{Code: proto.CodeConflict}
				}
				n++
			}
		}
		if n == 0 {
			return nil, notFound()
		}
		for k := range files {
			if strings.HasPrefix(k, fp+"/") {
				delete(files, k)
			}
		}
		return proto.FileDeleted{User: p.User, Path: fp, Deleted: n}, nil
	}
	h["files.recent"] = func(c *Call) (any, error) {
		var p proto.FilesRecentQuery
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.After < 0 || p.Since < 0 || p.Limit < 0 || p.Limit > proto.MaxFilesRecent {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := proto.FilesRecent{Files: []proto.SavedFile{}}
		for _, f := range s.st.Saved {
			out.Last = max(out.Last, f.ID)
			if f.ID <= p.After || f.Time < p.Since {
				continue
			}
			if len(out.Files) == or(p.Limit, 100) {
				out.More = true
				continue
			}
			out.Files = append(out.Files, f)
		}
		return out, nil
	}
	h["logs.read"] = func(c *Call) (any, error) {
		var p proto.LogFilter
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		limit := or(p.Max, 500)
		all := filterLogs(s.st.Logs, p, 0)
		return proto.LogEntries{Entries: filterLogs(s.st.Logs, p, limit), Truncated: len(all) > limit}, nil
	}
	h["web.pages"] = func(c *Call) (any, error) {
		var p proto.WebPagesRequest
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []proto.WebPage{}
		for _, pg := range s.st.Pages {
			if p.Display == nil || pg.Display != nil && *pg.Display == *p.Display {
				out = append(out, pg.WebPage)
			}
		}
		return proto.WebPages{Pages: out, Unreachable: []string{}, WebViews: "debuggable"}, nil
	}
	h["web.fetch"] = func(c *Call) (any, error) {
		var p proto.WebFetchRequest
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(p.AllowHosts) == 0 {
			return nil, &proto.Error{Code: proto.CodeBadRequest}
		}
		if p.Session != "" && !slices.ContainsFunc(s.st.Sessions, func(b proto.BrowserSession) bool { return b.Name == p.Session }) {
			return nil, &proto.Error{Code: proto.CodeNoSlot}
		}
		r, ok := s.st.Fetched[p.URL]
		if !ok {
			return nil, &proto.Error{Code: proto.CodeNetwork}
		}
		return r, nil
	}
	h["browser.sessions.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []proto.BrowserSession{}
		if !slices.ContainsFunc(s.st.Sessions, func(b proto.BrowserSession) bool { return b.Name == "" }) {
			out = append(out, proto.BrowserSession{Sites: []string{}, Pages: []proto.BrowserSessionPage{}})
		}
		return append(out, s.st.Sessions...), nil
	}
	h["browser.sessions.clear"] = func(c *Call) (any, error) {
		var p proto.BrowserSessionClear
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Sessions, func(b proto.BrowserSession) bool { return b.Name == p.Name })
		if i < 0 {
			if p.Name == "" {
				return proto.BrowserSessionCleared{}, nil
			}
			return nil, notFound()
		}
		sites := slices.DeleteFunc(slices.Clone(s.st.Sessions[i].Sites), func(h string) bool { return p.Site == "" || h == p.Site || strings.HasSuffix(h, "."+p.Site) })
		r := proto.BrowserSessionCleared{Cookies: len(s.st.Sessions[i].Sites) - len(sites)}
		s.st.Sessions[i].Sites = sites
		return r, nil
	}
	h["browser.sessions.remove"] = func(c *Call) (any, error) {
		var p proto.BrowserSessionsRemove
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if slices.Contains(p.Names, "") {
			return nil, bad()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.st.Sessions = slices.DeleteFunc(s.st.Sessions, func(b proto.BrowserSession) bool { return slices.Contains(p.Names, b.Name) })
		return p.Names, nil
	}
	snapshot := func(format string) Handler {
		return func(c *Call) (any, error) {
			var p proto.WebSnapshotRequest
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			f := format
			if f == "" {
				f = p.Format
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			i := slices.IndexFunc(s.st.Pages, func(pg WebPage) bool { return pg.Page == p.Page })
			if i < 0 {
				return nil, notFound()
			}
			pg := s.st.Pages[i]
			r := proto.WebSnapshot{Page: pg.Page, URL: pg.URL, Title: pg.Title, Format: f}
			switch f {
			case proto.WebLinks:
				r.Links = slices.Clone(pg.Links)
			case proto.WebImages:
				r.Images = slices.Clone(pg.Images)
			case proto.WebHTMLClean, proto.WebMarkdown, proto.WebText:
				content := pg.Content[f]
				limit := or(p.MaxBytes, 1<<20)
				if len(content) > limit {
					content, r.Truncated = content[:limit], true
				}
				r.Content, r.Bytes = content, len(pg.Content[f])
			default:
				return nil, bad()
			}
			return r, nil
		}
	}
	h["web.snapshot"] = snapshot("")
	h["web.markdown"] = snapshot(proto.WebMarkdown)
	h["web.text"] = snapshot(proto.WebText)
	h["web.links"] = snapshot(proto.WebLinks)
	h["web.images"] = snapshot(proto.WebImages)
	h["web.html"] = snapshot(proto.WebHTMLClean)
	h["web.forms"] = func(c *Call) (any, error) {
		var p proto.WebFormsRequest
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.st.Pages, func(pg WebPage) bool { return pg.Page == p.Page })
		if i < 0 {
			return nil, notFound()
		}
		pg := s.st.Pages[i]
		forms := slices.Clone(pg.Forms)
		if forms == nil {
			forms = []proto.WebForm{}
		}
		return proto.WebForms{Page: pg.Page, URL: pg.URL, Title: pg.Title, Forms: forms}, nil
	}
}

func (s *Server) find(sel proto.Selector, limit int) []proto.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []proto.Node{}
	var walk func(ns []proto.Node, display int)
	walk = func(ns []proto.Node, display int) {
		for _, n := range ns {
			if len(out) >= limit {
				return
			}
			if matches(sel, n) {
				m := n
				m.Children = nil
				m.Display = proto.Int(display)
				out = append(out, m)
			}
			walk(n.Children, display)
		}
	}
	for _, w := range s.st.Windows {
		if sel.Display == nil || *sel.Display == w.Display {
			walk(w.Nodes, w.Display)
		}
	}
	if sel.Index != nil {
		if *sel.Index >= len(out) {
			return []proto.Node{}
		}
		return out[*sel.Index : *sel.Index+1]
	}
	return out
}

func (s *Server) byRef(ref string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found bool
	var walk func(ns []proto.Node)
	walk = func(ns []proto.Node) {
		for _, n := range ns {
			found = found || n.Ref == ref
			walk(n.Children)
		}
	}
	for _, w := range s.st.Windows {
		walk(w.Nodes)
	}
	return found
}

func matches(sel proto.Selector, n proto.Node) bool {
	has := func(want, got string) bool {
		if want == "" {
			return true
		}
		if sel.Exact {
			return want == got
		}
		return strings.Contains(strings.ToLower(got), strings.ToLower(want))
	}
	return (sel.Role == "" || sel.Role == n.Role) && has(sel.Name, n.Name) && has(sel.Text, n.Text) && has(sel.Desc, n.Desc) &&
		(sel.ID == "" || n.ID == sel.ID || strings.HasSuffix(n.ID, ":id/"+sel.ID)) && (sel.Class == "" || sel.Class == n.Class) &&
		(sel.Package == "" || sel.Package == n.Package) && (sel.Clickable == nil || *sel.Clickable == n.Clickable) &&
		(sel.Editable == nil || *sel.Editable == n.Editable)
}

func or(v, d int) int {
	if v <= 0 {
		return d
	}
	return v
}

func or2(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func or3(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *Server) serveAudio(nc net.Conn) {
	br := bufio.NewReader(nc)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req proto.AudioRequest
	if json.Unmarshal(line, &req) != nil {
		refuse(nc, proto.CodeBadParams)
		return
	}
	if req.SampleRate == 0 {
		req.SampleRate = 48000
	}
	if req.Channels == 0 {
		req.Channels = 2
	}
	if req.Bitrate == 0 {
		req.Bitrate = req.Channels * 64000
	}
	if (req.Format != proto.AudioOpus && req.Format != proto.AudioPCM) || !slices.Contains([]int{8000, 12000, 16000, 24000, 48000}, req.SampleRate) ||
		req.Channels < 1 || req.Channels > 2 || req.Bitrate < 6000 || req.Bitrate > 510000 {
		refuse(nc, proto.CodeBadParams)
		return
	}
	s.mu.Lock()
	pcm, packets := slices.Clone(s.st.AudioPCM), slices.Clone(s.st.AudioPackets)
	s.mu.Unlock()
	if req.Format == proto.AudioPCM {
		if reply(nc, map[string]any{"ok": true, "format": "pcm", "encoding": "s16le", "sampleRate": req.SampleRate, "channels": req.Channels}) != nil {
			return
		}
		go func() { _, _ = nc.Write(pcm) }()
	} else {
		head := []byte("OpusHead\x01\x00\x38\x01\x00\x00\x00\x00\x00\x00\x00")
		head[9] = byte(req.Channels)
		binary.LittleEndian.PutUint32(head[12:], uint32(req.SampleRate))
		if reply(nc, map[string]any{"ok": true, "format": "opus", "sampleRate": req.SampleRate, "channels": req.Channels, "bitrate": req.Bitrate,
			"framing": "length-pts", "preSkip": 312, "opusHead": head}) != nil {
			return
		}
		go func() {
			for i, p := range packets {
				var h [12]byte
				binary.BigEndian.PutUint32(h[:4], uint32(len(p)))
				binary.BigEndian.PutUint64(h[4:], uint64(i)*20000)
				if _, err := nc.Write(append(h[:], p...)); err != nil {
					return
				}
			}
		}()
	}
	_, _ = io.Copy(io.Discard, br)
}
