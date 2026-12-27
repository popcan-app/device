package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxMessage      = 64 << 20
	maxBrowserMsg   = 4 << 20
	maxListBody     = 1 << 20
	maxProcUnix     = 8 << 20
	maxTargets      = 200
	maxSockets      = 32
	maxDials        = 8
	listTimeout     = 3 * time.Second
	tabTimeout      = 500 * time.Millisecond
	chromeSocket    = "chrome_devtools_remote"
	webviewPrefix   = "webview_devtools_remote_"
	ChromiumPackage = "org.chromium.chrome"
)

var errUntrusted = errors.New("the socket is not served by its browser")

var (
	socketName  = regexp.MustCompile(`^(chrome_devtools_remote(_[0-9]{1,10})?|webview_devtools_remote_[0-9]{1,10})$`)
	targetID    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	slotPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

type dialFunc func(ctx context.Context, socket string) (net.Conn, error)

func dialAbstract(ctx context.Context, socket string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", "@"+socket)
}

type Target struct {
	Browser     string         `json:"browser"`
	PID         int            `json:"pid,omitempty"`
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	URL         string         `json:"url"`
	Attached    *bool          `json:"attached,omitempty"`
	Visible     *bool          `json:"visible,omitempty"`
	Empty       *bool          `json:"empty,omitempty"`
	Screen      []int          `json:"screen,omitempty"`
	WindowID    int64          `json:"windowId,omitempty"`
	Window      []int          `json:"window,omitempty"`
	DisplayID   *int           `json:"displayId,omitempty"`
	Slot        string         `json:"slot,omitempty"`
	Description map[string]any `json:"-"`
}

func (t Target) Page() string { return t.Browser + "/" + t.ID }

func splitPage(page string) (string, string, error) {
	b, id, ok := strings.Cut(page, "/")
	if !ok || !socketName.MatchString(b) || !targetID.MatchString(id) {
		return "", "", errors.New("page: not a page id from web.pages")
	}
	return b, id, nil
}

func socketPID(socket string) int {
	i := strings.LastIndexByte(socket, '_')
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(socket[i+1:])
	if err != nil {
		return 0
	}
	return n
}

func trustedServer(socket string, uid uint32, pid int32, chromiumUID uint32, haveChromium bool) bool {
	if strings.HasPrefix(socket, webviewPrefix) {
		return pid > 0 && int(pid) == socketPID(socket)
	}
	return haveChromium && uid == chromiumUID
}

func devtoolsSockets(procNetUnix []byte) []string {
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(procNetUnix))
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 8 || f[3] != "00010000" || !strings.HasPrefix(f[7], "@") {
			continue
		}
		name := f[7][1:]
		if socketName.MatchString(name) && !seen[name] {
			seen[name] = true
			out = append(out, name)
			if len(out) == maxSockets {
				break
			}
		}
	}
	return out
}

func readProcNetUnix() ([]byte, error) {
	f, err := os.Open("/proc/net/unix")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxProcUnix))
}

type devtools struct {
	dial    dialFunc
	sockets func() ([]string, error)
	mu      sync.Mutex
	tabs    map[string]string
}

func (d *devtools) httpClient(socket string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return d.dial(ctx, socket)
			},
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (d *devtools) getJSON(ctx context.Context, socket, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return err
	}
	resp, err := d.httpClient(socket).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxListBody+1))
	if err != nil {
		return err
	}
	if len(b) > maxListBody {
		return errors.New(path + ": answer too large")
	}
	return json.Unmarshal(b, v)
}

type listEntry struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Attached    *bool  `json:"attached"`
}

func (d *devtools) list(ctx context.Context, socket string) ([]Target, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	// Asked before the list, which alone tells the session: a page made in between must not come without it.
	infos, infosErr := d.browserTargets(ctx, socket)
	var entries []listEntry
	if err := d.getJSON(ctx, socket, "/json/list", &entries); err != nil {
		return nil, err
	}
	byID := map[string]Target{}
	var out []Target
	for _, e := range entries {
		if !targetID.MatchString(e.ID) {
			continue
		}
		t := Target{Browser: socket, PID: socketPID(socket), ID: e.ID, Type: e.Type, Title: e.Title, URL: e.URL, Attached: e.Attached}
		if e.Description != "" {
			var desc map[string]any
			if json.Unmarshal([]byte(e.Description), &desc) == nil {
				t.Description = desc
				t.Attached = boolField(desc, "attached", t.Attached)
				t.Visible = boolField(desc, "visible", nil)
				t.Empty = boolField(desc, "empty", nil)
				if di, ok := desc["displayId"].(float64); ok && math.Trunc(di) == di && di >= 0 && di <= 1<<30 {
					v := int(di)
					t.DisplayID = &v
				}
				if sl, ok := desc["slot"].(string); ok && slotPattern.MatchString(sl) {
					t.Slot = sl
				}
				if x, ok := desc["screenX"].(float64); ok {
					y, _ := desc["screenY"].(float64)
					w, _ := desc["width"].(float64)
					h, _ := desc["height"].(float64)
					t.Screen = []int{int(x), int(y), int(w), int(h)}
				}
			}
		}
		byID[t.ID] = t
		out = append(out, t)
	}
	if infosErr == nil {
		d.matchTabs(ctx, socket, infos, byID)
		out = out[:0]
		for _, t := range infos {
			if e, ok := byID[t.ID]; ok {
				t.Visible, t.Empty, t.Screen, t.Description = e.Visible, e.Empty, e.Screen, e.Description
				t.DisplayID, t.Slot = e.DisplayID, e.Slot
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// matchTabs finds the targets of list entries that Chromium names by the number of their tab: only the list
// tells a page's session and display, and only its target id can be used for anything else.
func (d *devtools) matchTabs(ctx context.Context, socket string, infos []Target, byID map[string]Target) {
	live := map[string]bool{}
	for _, t := range infos {
		live[t.ID] = true
	}
	found := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	dials := make(chan struct{}, maxDials)
	d.mu.Lock()
	known := d.tabs
	d.mu.Unlock()
	for id, t := range byID {
		if live[id] || t.Type != "page" || t.DisplayID == nil && t.Slot == "" {
			continue
		}
		if target := known[socket+"/"+id]; live[target] {
			found[id] = target
			continue
		}
		wg.Go(func() {
			dials <- struct{}{}
			defer func() { <-dials }()
			if target := d.targetOf(ctx, socket, id); live[target] {
				mu.Lock()
				found[id] = target
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(found) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	next := map[string]string{}
	for k, v := range d.tabs {
		if !strings.HasPrefix(k, socket+"/") {
			next[k] = v
		}
	}
	for id, target := range found {
		byID[target] = byID[id]
		next[socket+"/"+id] = target
	}
	d.tabs = next
}

func (d *devtools) targetOf(ctx context.Context, socket, id string) string {
	ctx, cancel := context.WithTimeout(ctx, tabTimeout)
	defer cancel()
	s, err := d.open(ctx, socket, "/devtools/page/"+id, maxBrowserMsg)
	if err != nil {
		return ""
	}
	defer s.close()
	var r struct {
		Info struct {
			ID string `json:"targetId"`
		} `json:"targetInfo"`
	}
	if s.call(ctx, "Target.getTargetInfo", nil, &r) != nil {
		return ""
	}
	return r.Info.ID
}

func (d *devtools) browserTargets(ctx context.Context, socket string) ([]Target, error) {
	s, err := d.browserLimit(ctx, socket, maxBrowserMsg)
	if err != nil {
		return nil, err
	}
	defer s.close()
	var r struct {
		Infos []struct {
			ID       string `json:"targetId"`
			Type     string `json:"type"`
			Title    string `json:"title"`
			URL      string `json:"url"`
			Attached bool   `json:"attached"`
		} `json:"targetInfos"`
	}
	if err := s.call(ctx, "Target.getTargets", nil, &r); err != nil {
		return nil, err
	}
	var out []Target
	for _, i := range r.Infos {
		if !targetID.MatchString(i.ID) || len(out) >= maxTargets {
			continue
		}
		attached := i.Attached
		t := Target{Browser: socket, PID: socketPID(socket), ID: i.ID, Type: i.Type, Title: i.Title, URL: i.URL, Attached: &attached}
		if i.Type == "page" {
			var w struct {
				WindowID int64 `json:"windowId"`
				Bounds   struct {
					Left   int `json:"left"`
					Top    int `json:"top"`
					Width  int `json:"width"`
					Height int `json:"height"`
				} `json:"bounds"`
			}
			if s.call(ctx, "Browser.getWindowForTarget", map[string]any{"targetId": i.ID}, &w) == nil && w.WindowID != 0 {
				t.WindowID = w.WindowID
				t.Window = []int{w.Bounds.Left, w.Bounds.Top, w.Bounds.Width, w.Bounds.Height}
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func boolField(m map[string]any, k string, def *bool) *bool {
	if v, ok := m[k].(bool); ok {
		return &v
	}
	return def
}

func (d *devtools) targets(ctx context.Context) ([]Target, []string, error) {
	sockets, err := d.sockets()
	if err != nil {
		return nil, nil, err
	}
	type res struct {
		t   []Target
		err error
	}
	if len(sockets) > maxSockets {
		sockets = sockets[:maxSockets]
	}
	results := make([]res, len(sockets))
	slots := make(chan struct{}, maxDials)
	var wg sync.WaitGroup
	for i, s := range sockets {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			t, err := d.list(ctx, s)
			results[i] = res{t, err}
		})
	}
	wg.Wait()
	var all []Target
	var failed []string
	for i, r := range results {
		if r.err != nil {
			failed = append(failed, sockets[i])
			continue
		}
		all = append(all, r.t...)
	}
	if len(all) > maxTargets {
		all = all[:maxTargets]
	}
	return all, failed, nil
}

func (d *devtools) find(ctx context.Context, page string) (Target, error) {
	socket, id, err := splitPage(page)
	if err != nil {
		return Target{}, &failure{"bad_params", err.Error()}
	}
	list, err := d.list(ctx, socket)
	if err != nil {
		return Target{}, &failure{"not_found", "no such browser: " + socket}
	}
	for _, t := range list {
		if t.ID == id {
			return t, nil
		}
	}
	return Target{}, &failure{"not_found", "no such page"}
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string { return fmt.Sprintf("devtools: %s (%d)", e.Message, e.Code) }

type session struct {
	c      *websocket.Conn
	mu     sync.Mutex
	next   int
	wait   map[int]chan message
	events chan message
	done   chan struct{}
	err    error
}

type message struct {
	ID     int             `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *cdpError       `json:"error,omitempty"`
}

func (d *devtools) open(ctx context.Context, socket, path string, limit int64) (*session, error) {
	c, _, err := websocket.Dial(ctx, "ws://localhost"+path, &websocket.DialOptions{HTTPClient: d.httpClient(socket)})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(limit)
	s := &session{c: c, wait: map[int]chan message{}, events: make(chan message, 64), done: make(chan struct{})}
	go s.read()
	return s, nil
}

func (d *devtools) page(ctx context.Context, page string) (*session, Target, error) {
	t, err := d.find(ctx, page)
	if err != nil {
		return nil, t, err
	}
	s, err := d.open(ctx, t.Browser, "/devtools/page/"+t.ID, maxMessage)
	if err != nil {
		return nil, t, &failure{"unavailable", "connect to the page: " + err.Error()}
	}
	return s, t, nil
}

func (d *devtools) browser(ctx context.Context, socket string) (*session, error) {
	return d.browserLimit(ctx, socket, maxMessage)
}

func (d *devtools) browserLimit(ctx context.Context, socket string, limit int64) (*session, error) {
	if !socketName.MatchString(socket) {
		return nil, &failure{"bad_params", "browser: not a browser from web.pages"}
	}
	var v struct {
		URL string `json:"webSocketDebuggerUrl"`
	}
	if err := d.getJSON(ctx, socket, "/json/version", &v); err != nil {
		return nil, &failure{"not_found", "no such browser: " + socket}
	}
	i := strings.Index(v.URL, "/devtools/browser")
	if i < 0 {
		return nil, &failure{"unavailable", "the browser has no browser target"}
	}
	s, err := d.open(ctx, socket, v.URL[i:], limit)
	if err != nil {
		return nil, &failure{"unavailable", "connect to the browser: " + err.Error()}
	}
	return s, nil
}

func (s *session) read() {
	defer close(s.done)
	for {
		_, b, err := s.c.Read(context.Background())
		if err != nil {
			s.mu.Lock()
			s.err = err
			for _, ch := range s.wait {
				close(ch)
			}
			s.wait = map[int]chan message{}
			s.mu.Unlock()
			return
		}
		var m message
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID != 0 {
			s.mu.Lock()
			ch := s.wait[m.ID]
			delete(s.wait, m.ID)
			s.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		if m.Method != "" {
			select {
			case s.events <- m:
			default:
			}
		}
	}
}

func (s *session) call(ctx context.Context, method string, params any, out any) error {
	s.mu.Lock()
	if s.err != nil {
		s.mu.Unlock()
		return s.err
	}
	s.next++
	id := s.next
	ch := make(chan message, 1)
	s.wait[id] = ch
	s.mu.Unlock()
	if params == nil {
		params = struct{}{}
	}
	b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := s.c.Write(ctx, websocket.MessageText, b); err != nil {
		return err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return errors.New("devtools connection closed")
		}
		if m.Error != nil {
			return m.Error
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.wait, id)
		s.mu.Unlock()
		return ctx.Err()
	}
}

func (s *session) waitEvent(ctx context.Context, match func(message) bool) error {
	for {
		select {
		case m := <-s.events:
			if match(m) {
				return nil
			}
		case <-s.done:
			return errors.New("devtools connection closed")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *session) close() {
	s.c.Close(websocket.StatusNormalClosure, "")
}
