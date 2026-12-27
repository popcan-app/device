package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

type fakeBrowser struct {
	dead     bool
	clear    http.HandlerFunc
	t        *testing.T
	snapshot []byte
	mu       sync.Mutex
	calls    []string
	browser  []string
	cookies  []cdpCookie
	tabs     bool
}

func (f *fakeBrowser) answer(path, method string, params json.RawMessage) (any, *cdpError) {
	f.mu.Lock()
	f.calls = append(f.calls, method+" "+string(params))
	if path == "/devtools/browser" {
		f.browser = append(f.browser, method)
	}
	f.mu.Unlock()
	if path == "/devtools/browser" && method == "Storage.clearDataForOrigin" {
		return nil, &cdpError{Code: -32603, Message: "Internal error"}
	}
	switch method {
	case "Target.getTargets":
		return map[string]any{"targetInfos": []any{
			map[string]any{"targetId": "AB12", "type": "page", "title": "Shop", "url": "https://shop.example/a/b.html", "attached": false},
			map[string]any{"targetId": "SW1", "type": "service_worker", "url": "https://shop.example/sw.js"},
		}}, nil
	case "Browser.getWindowForTarget":
		return map[string]any{"windowId": 77, "bounds": map[string]any{"left": 0, "top": 0, "width": 412, "height": 915}}, nil
	case "DOMSnapshot.captureSnapshot":
		return json.RawMessage(f.snapshot), nil
	case "Page.enable", "Network.clearBrowserCookies", "Network.clearBrowserCache", "DOMStorage.enable", "Storage.clearDataForOrigin", "Network.deleteCookies", "Storage.setCookies", "DOMStorage.clear":
		return struct{}{}, nil
	case "Page.navigate":
		return map[string]any{"frameId": "F", "loaderId": "L"}, nil
	case "Network.getCookies", "Storage.getCookies":
		return map[string]any{"cookies": f.cookies}, nil
	case "DOMStorage.getDOMStorageItems":
		var p struct {
			ID struct {
				Local bool `json:"isLocalStorage"`
			} `json:"storageId"`
		}
		_ = json.Unmarshal(params, &p)
		if p.ID.Local {
			return map[string]any{"entries": [][]string{{"cart", strings.Repeat("x", 5000)}, {"theme", "dark"}}}, nil
		}
		return map[string]any{"entries": [][]string{{"tab", "1"}}}, nil
	case "IndexedDB.requestDatabaseNames":
		return map[string]any{"databaseNames": []string{"shop"}}, nil
	case "IndexedDB.requestDatabase":
		return map[string]any{"databaseWithObjectStores": map[string]any{"name": "shop", "version": 3, "objectStores": []any{map[string]any{"name": "items"}}}}, nil
	case "CacheStorage.requestCacheNames":
		return map[string]any{"caches": []any{map[string]any{"cacheName": "v1"}}}, nil
	case "Storage.getUsageAndQuota":
		return map[string]any{"usage": 1234, "quota": 99999, "usageBreakdown": []any{map[string]any{"storageType": "indexeddb", "usage": 1000}, map[string]any{"storageType": "websql", "usage": 0}}}, nil
	case "DOM.getDocument":
		return map[string]any{"root": map[string]any{"nodeId": 1, "documentURL": "https://shop.example/a/b.html"}}, nil
	case "DOM.getOuterHTML":
		return map[string]any{"outerHTML": "<html><body><script>x</script>hi</body></html>"}, nil
	}
	if method == "Target.getTargetInfo" && path == "/devtools/page/0" {
		return map[string]any{"targetInfo": map[string]any{"targetId": "AB12"}}, nil
	}
	return nil, &cdpError{Code: -32601, Message: "'" + method + "' wasn't found"}
}

func (f *fakeBrowser) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.clear != nil && r.URL.Path == "/json/popcan/clear" {
		f.clear(w, r)
		return
	}
	switch r.URL.Path {
	case "/json/popcan/clear":
		http.NotFound(w, r)
		return
	case "/devtools/page/dead":
		<-r.Context().Done()
		return
	case "/json/list":
		id := "AB12"
		if f.tabs {
			id = "0"
		}
		if f.dead {
			_, _ = w.Write([]byte(`[{"id":"AB12","type":"page","description":"{\"slot\":\"agent_a\"}"},{"id":"dead","type":"page","description":"{\"slot\":\"agent_a\"}"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"` + id + `","type":"page","title":"Shop","url":"https://shop.example/a/b.html","description":"{\"attached\":true,\"visible\":true,\"screenX\":0,\"screenY\":100,\"width\":1080,\"height\":2000,\"displayId\":3,\"slot\":\"agent_a\"}"},{"id":"bad id","type":"page"}]`))
		return
	case "/json/version":
		_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"ws://localhost:9222/devtools/browser"}`))
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "origin", http.StatusForbidden)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 24)
	ctx := r.Context()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.Unmarshal(b, &m)
		res, cerr := f.answer(r.URL.Path, m.Method, m.Params)
		out := map[string]any{"id": m.ID}
		if cerr != nil {
			out["error"] = cerr
		} else {
			out["result"] = res
		}
		ob, _ := json.Marshal(out)
		if err := c.Write(ctx, websocket.MessageText, ob); err != nil {
			return
		}
		if m.Method == "Page.navigate" {
			ev, _ := json.Marshal(map[string]any{"method": "Page.loadEventFired", "params": map[string]any{}})
			_ = c.Write(ctx, websocket.MessageText, ev)
		}
	}
}

func newOps(t *testing.T) (*ops, *fakeBrowser) {
	f := &fakeBrowser{t: t, snapshot: fakeSnapshot(t, "https://shop.example/a/b.html", "Shop", testPage),
		cookies: []cdpCookie{
			{Name: "sid", Value: "s3cr3t", Domain: "shop.example", Path: "/", Expires: -1, Session: true, HTTPOnly: true, Secure: true},
			{Name: "pref", Value: "1", Domain: ".shop.example", Path: "/", Expires: 1893456000.4},
			{Name: "other", Value: "x", Domain: "other.example", Path: "/"},
		}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "http://")
	dt := &devtools{
		dial: func(ctx context.Context, socket string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		},
		sockets: func() ([]string, error) {
			return []string{"chrome_devtools_remote", "webview_devtools_remote_4242"}, nil
		},
	}
	return &ops{dt: dt}, f
}

func call(t *testing.T, o *ops, line string) map[string]any {
	t.Helper()
	var rep struct {
		OK     bool           `json:"ok"`
		Result map[string]any `json:"result"`
		Error  *failure       `json:"error"`
	}
	if err := json.Unmarshal(o.handle(context.Background(), context.Background(), []byte(line)), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		return map[string]any{"error": rep.Error.Code, "message": rep.Error.Message}
	}
	return rep.Result
}

func TestOps(t *testing.T) {
	o, f := newOps(t)
	r := call(t, o, `{"id":1,"method":"targets"}`)
	ts := r["targets"].([]any)
	if len(ts) != 4 {
		t.Fatalf("targets = %v", r)
	}
	first := ts[0].(map[string]any)
	if first["page"] != "chrome_devtools_remote/AB12" || first["windowId"].(float64) != 77 || first["visible"] != true {
		t.Errorf("first target = %v", first)
	}
	if ts[2].(map[string]any)["pid"].(float64) != 4242 {
		t.Errorf("webview target = %v", ts[2])
	}

	tests := []struct {
		name  string
		line  string
		check func(map[string]any) bool
	}{
		{"markdown", `{"method":"snapshot","params":{"target":"chrome_devtools_remote/AB12","format":"markdown"}}`,
			func(r map[string]any) bool {
				return strings.Contains(r["content"].(string), "# Fresh *cans*") && r["url"] == "https://shop.example/a/b.html"
			}},
		{"markdown truncated", `{"method":"snapshot","params":{"page":"chrome_devtools_remote/AB12","format":"markdown","maxBytes":20}}`,
			func(r map[string]any) bool { return len(r["content"].(string)) <= 20 && r["truncated"] == true }},
		{"links", `{"method":"snapshot","params":{"page":"chrome_devtools_remote/AB12","format":"links"}}`,
			func(r map[string]any) bool { return len(r["links"].([]any)) == 4 }},
		{"bad format", `{"method":"snapshot","params":{"page":"chrome_devtools_remote/AB12","format":"pdf"}}`,
			func(r map[string]any) bool { return r["error"] == "bad_params" }},
		{"unknown page", `{"method":"snapshot","params":{"page":"chrome_devtools_remote/NOPE","format":"text"}}`,
			func(r map[string]any) bool { return r["error"] == "not_found" }},
		{"foreign socket", `{"method":"snapshot","params":{"page":"popcan.device/AB12","format":"text"}}`,
			func(r map[string]any) bool { return r["error"] == "bad_params" }},
		{"forms", `{"method":"forms","params":{"page":"chrome_devtools_remote/AB12"}}`,
			func(r map[string]any) bool { return len(r["forms"].([]any)) == 2 }},
		{"dom", `{"method":"dom","params":{"page":"chrome_devtools_remote/AB12","maxNodes":10}}`,
			func(r map[string]any) bool { return r["truncated"] == true && r["root"] != nil }},
		{"navigate", `{"method":"navigate","params":{"page":"chrome_devtools_remote/AB12","url":"https://shop.example/c"}}`,
			func(r map[string]any) bool { return r["loaded"] == true }},
		{"navigate file", `{"method":"navigate","params":{"page":"chrome_devtools_remote/AB12","url":"file:///data/x"}}`,
			func(r map[string]any) bool { return r["error"] == "bad_params" }},
		{"cookies page", `{"method":"cookies","params":{"page":"chrome_devtools_remote/AB12"}}`,
			func(r map[string]any) bool {
				c := r["cookies"].([]any)
				return len(c) == 3 && c[0].(map[string]any)["value"] == "s3cr3t" && c[1].(map[string]any)["expires"].(float64) == 1893456000
			}},
		{"cookies site without values", `{"method":"cookies","params":{"site":"https://www.shop.example/x","values":false}}`,
			func(r map[string]any) bool {
				c := r["cookies"].([]any)
				_, has := c[0].(map[string]any)["value"]
				return len(c) == 2 && !has && r["origin"] == "https://www.shop.example"
			}},
		{"cookies clear by name", `{"method":"cookies.clear","params":{"site":"https://shop.example","name":"sid"}}`,
			func(r map[string]any) bool { return r["deleted"].(float64) == 1 }},
		{"storage page", `{"method":"storage","params":{"page":"chrome_devtools_remote/AB12","valueMax":100}}`,
			func(r map[string]any) bool {
				l := r["localStorage"].([]any)
				u := r["usage"].(map[string]any)["byType"].(map[string]any)
				_, websql := u["websql"]
				return len(l) == 2 && l[0].(map[string]any)["truncated"] == true && len(r["sessionStorage"].([]any)) == 1 &&
					r["indexedDB"].([]any)[0].(map[string]any)["stores"].([]any)[0] == "items" && !websql
			}},
		{"storage site has no session storage", `{"method":"storage","params":{"site":"https://shop.example"}}`,
			func(r map[string]any) bool { _, s := r["sessionStorage"]; return !s && r["localStorage"] != nil }},
		{"storage clear default", `{"method":"storage.clear","params":{"page":"chrome_devtools_remote/AB12"}}`,
			func(r map[string]any) bool {
				return strings.Contains(strings.Join(toStrings(r["cleared"]), ","), "session_storage") && !strings.Contains(strings.Join(toStrings(r["cleared"]), ","), "cookies")
			}},
		{"storage clear site", `{"method":"storage.clear","params":{"site":"https://shop.example","types":["local_storage"]}}`,
			func(r map[string]any) bool { return strings.Join(toStrings(r["cleared"]), ",") == "local_storage" }},
		{"storage clear bad type", `{"method":"storage.clear","params":{"site":"https://shop.example","types":["everything"]}}`,
			func(r map[string]any) bool { return r["error"] == "bad_params" }},
		{"storage site not http", `{"method":"storage","params":{"site":"file:///x"}}`,
			func(r map[string]any) bool { return r["error"] == "bad_params" }},
		{"eval", `{"method":"eval","params":{"page":"chrome_devtools_remote/AB12","expression":"1"}}`, func(r map[string]any) bool { return r["error"] == "unknown_method" }},
		{"raw html", `{"method":"html","params":{"page":"chrome_devtools_remote/AB12"}}`,
			func(r map[string]any) bool { return strings.Contains(r["content"].(string), "<script>") }},
		{"unknown", `{"method":"nope"}`, func(r map[string]any) bool { return r["error"] == "unknown_method" }},
		{"garbage", `nope`, func(r map[string]any) bool { return r["error"] == "bad_request" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if r := call(t, o, tt.line); !tt.check(r) {
				t.Errorf("result = %v", r)
			}
		})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	joined := strings.Join(f.calls, "\n")
	if !strings.Contains(joined, `Storage.setCookies {"cookies":[{"domain":"shop.example","expires":1,"httpOnly":true,"name":"sid"`) {
		t.Errorf("site cookie not expired through Storage.setCookies:\n%s", joined)
	}
	if !strings.Contains(joined, `"storageTypes":"local_storage,indexeddb,cache_storage,service_workers,file_systems,websql"`) {
		t.Errorf("default clear types:\n%s", joined)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestDevtoolsSockets(t *testing.T) {
	in := `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 7014440 @chrome_devtools_remote
0000000000000000: 00000002 00000000 00010000 0001 01 7014441 @webview_devtools_remote_4242
0000000000000000: 00000003 00000000 00000000 0001 03 7014442 @webview_devtools_remote_4242
0000000000000000: 00000002 00000000 00010000 0001 01 7014443 @popcan.device
0000000000000000: 00000002 00000000 00010000 0001 01 7014444 @webview_devtools_remote_x
0000000000000000: 00000002 00000000 00010000 0001 01 7014445 /dev/socket/chrome_devtools_remote
`
	got := devtoolsSockets([]byte(in))
	if strings.Join(got, ",") != "chrome_devtools_remote,webview_devtools_remote_4242" {
		t.Errorf("sockets = %v", got)
	}
}

func TestSplitPage(t *testing.T) {
	for page, ok := range map[string]bool{
		"chrome_devtools_remote/0":                          true,
		"webview_devtools_remote_12/AB-12.x":                true,
		"chrome_devtools_remote":                            false,
		"popcan.device/1":                                   false,
		"webview_devtools_remote_12/../x":                   false,
		"chrome_devtools_remote/a b":                        false,
		"chrome_devtools_remote_99/0":                       true,
		"webview_devtools_remote_/0":                        false,
		"chrome_devtools_remote/" + strings.Repeat("a", 65): false,
	} {
		if _, _, err := splitPage(page); (err == nil) != ok {
			t.Errorf("splitPage(%q) err = %v", page, err)
		}
	}
}

func TestTrustedServer(t *testing.T) {
	tests := []struct {
		socket string
		uid    uint32
		pid    int32
		have   bool
		want   bool
	}{
		{"chrome_devtools_remote", 10046, 900, true, true},
		{"chrome_devtools_remote_7", 10046, 900, true, true},
		{"chrome_devtools_remote", 10099, 900, true, false},
		{"chrome_devtools_remote", 10046, 900, false, false},
		{"webview_devtools_remote_4242", 10120, 4242, true, true},
		{"webview_devtools_remote_4242", 10120, 4243, true, false},
		{"webview_devtools_remote_4242", 10046, 0, true, false},
	}
	for _, tt := range tests {
		if got := trustedServer(tt.socket, tt.uid, tt.pid, 10046, tt.have); got != tt.want {
			t.Errorf("trustedServer(%s, uid %d, pid %d) = %t", tt.socket, tt.uid, tt.pid, got)
		}
	}
}

func TestDevtoolsSocketsCapped(t *testing.T) {
	var b strings.Builder
	for i := range maxSockets + 20 {
		fmt.Fprintf(&b, "0000000000000000: 00000002 00000000 00010000 0001 01 %d @webview_devtools_remote_%d\n", 7000000+i, 1000+i)
	}
	if got := devtoolsSockets([]byte(b.String())); len(got) != maxSockets {
		t.Fatalf("%d sockets", len(got))
	}
}

func TestEncodeKeepsHTML(t *testing.T) {
	if got := string(encode(reply{OK: true, Result: "<b>&</b>"})); !strings.Contains(got, `"<b>&</b>"`) || !strings.HasSuffix(got, "}\n") {
		t.Fatalf("encode: %q", got)
	}
}

func TestTargetsParsesDisplayIDAndSlot(t *testing.T) {
	o, _ := newOps(t)
	out := o.handle(context.Background(), context.Background(), []byte(`{"id":1,"method":"targets"}`))
	var rep struct {
		OK     bool `json:"ok"`
		Result struct {
			Targets []Target `json:"targets"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.OK || len(rep.Result.Targets) == 0 {
		t.Fatalf("unexpected targets reply: %s", out)
	}
	pg := rep.Result.Targets[0]
	if pg.DisplayID == nil || *pg.DisplayID != 3 {
		t.Fatalf("displayId = %v, want 3", pg.DisplayID)
	}
	if pg.Slot != "agent_a" {
		t.Fatalf("slot = %q, want agent_a", pg.Slot)
	}
}
