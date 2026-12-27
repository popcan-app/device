package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fetchOps(t *testing.T, h http.HandlerFunc) *ops {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &ops{dt: &devtools{
		dial: func(ctx context.Context, socket string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", srv.Listener.Addr().String())
		},
		sockets: func() ([]string, error) { return []string{chromeSocket}, nil },
	}}
}

func TestFetchAsksTheBrowser(t *testing.T) {
	var got map[string]any
	o := fetchOps(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/json/popcan/fetch" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true,"status":201,"url":"https://a.example/x","headers":{"etag":"1"},"body":"aGk=","truncated":true}`))
	})
	r := call(t, o, `{"id":1,"method":"fetch","params":{"url":"https://a.example/x","method":"POST","headers":{"X-A":"b"},"body":"eA==","slot":"display_0","allowHosts":["a.example"],"denyHosts":["b.example"],"maxBytes":99999999,"timeoutMs":999999,"other":1}}`)
	if r["status"] != 201.0 || r["body"] != "aGk=" || r["truncated"] != true || r["headers"].(map[string]any)["etag"] != "1" || r["ok"] != nil {
		t.Fatalf("answer %v", r)
	}
	if got["maxBytes"] != float64(maxFetchAnswer) || got["timeoutMs"] != 120000.0 || got["slot"] != "display_0" || got["other"] != nil || got["body"] != "eA==" {
		t.Fatalf("the browser was asked %v", got)
	}
}

func TestFetchErrorsAreCodes(t *testing.T) {
	const ask = `{"id":1,"method":"fetch","params":{"url":"https://a.example/","slot":"s","allowHosts":["*"],"timeoutMs":100}}`
	for code := range fetchErrors {
		o := fetchOps(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ok":false,"error":"` + code + `"}`))
		})
		if r := call(t, o, ask); r["error"] != code || r["message"] == "" {
			t.Errorf("%s arrives as %v", code, r)
		}
	}
	for status, want := range map[int]string{404: "unsupported", 405: "unavailable", 200: "unavailable"} {
		o := fetchOps(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		if r := call(t, o, ask); r["error"] != want {
			t.Errorf("HTTP %d arrives as %v, want %s", status, r, want)
		}
	}
	asked := false
	o := fetchOps(t, func(http.ResponseWriter, *http.Request) { asked = true })
	big := base64.StdEncoding.EncodeToString(make([]byte, maxFetchBody+3))
	for params, want := range map[string]string{
		`{"url":"https://a.example/","allowHosts":["*"]}`:                                                 "bad_request",
		`{"url":"https://a.example/","slot":"s"}`:                                                         "bad_request",
		`{"url":1,"slot":"s","allowHosts":["*"]}`:                                                         "bad_request",
		`{"url":"https://a.example/","slot":"s","allowHosts":["*"],"method":"POST","body":"` + big + `"}`: "too_large",
	} {
		if r := call(t, o, `{"id":1,"method":"fetch","params":`+params+`}`); r["error"] != want || asked {
			t.Errorf("%.80s: %v, want %s without asking the browser", params, r, want)
		}
	}
}

func TestTheLargestFetchFitsALine(t *testing.T) {
	answer := base64.StdEncoding.EncodeToString(make([]byte, maxFetchAnswer))
	o := fetchOps(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": 200, "url": "https://a.example/", "headers": map[string]string{}, "body": answer})
	})
	c, s := net.Pipe()
	defer c.Close()
	go o.serve(t.Context(), s)
	body := base64.StdEncoding.EncodeToString(make([]byte, maxFetchBody))
	go func() {
		_, _ = io.WriteString(c, `{"id":1,"method":"fetch","params":{"url":"https://a.example/","method":"POST","slot":"s","allowHosts":["*"],"body":"`+body+`"}}`+"\n")
	}()
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || !strings.Contains(line, answer) {
		t.Fatalf("%d bytes, %v", len(line), err)
	}
}

func TestAFetchEndsWhenItsCallerLeaves(t *testing.T) {
	began, ended := make(chan struct{}), make(chan struct{})
	o := fetchOps(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(began)
		<-r.Context().Done()
		close(ended)
	})
	c, s := net.Pipe()
	go o.serve(t.Context(), s)
	_, _ = io.WriteString(c, `{"id":1,"method":"fetch","params":{"url":"https://a.example/","slot":"s","allowHosts":["*"]}}`+"\n")
	<-began
	_ = c.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the request goes on")
	}
}
