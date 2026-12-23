package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
	defaultBytes   = 1 << 20
	maxBytesCap    = 8 << 20
)

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *failure) Error() string { return f.Code + ": " + f.Message }

type params struct {
	Page       string   `json:"page"`
	Target     string   `json:"target"`
	Browser    string   `json:"browser"`
	Site       string   `json:"site"`
	URL        string   `json:"url"`
	Format     string   `json:"format"`
	MaxBytes   int      `json:"maxBytes"`
	Max        int      `json:"max"`
	MaxNodes   int      `json:"maxNodes"`
	Hidden     bool     `json:"hidden"`
	Main       *bool    `json:"main"`
	Wait       *bool    `json:"wait"`
	TimeoutMs  int      `json:"timeoutMs"`
	Values     *bool    `json:"values"`
	Name       string   `json:"name"`
	Types      []string `json:"types"`
	ValueMax   int      `json:"valueMax"`
	Expression string   `json:"expression"`
}

func (p *params) page() (string, error) {
	if p.Page == "" {
		p.Page = p.Target
	}
	if p.Page == "" {
		return "", &failure{"bad_params", "page: required"}
	}
	return p.Page, nil
}

func (p *params) timeout() time.Duration {
	if p.TimeoutMs <= 0 {
		return defaultTimeout
	}
	return min(time.Duration(p.TimeoutMs)*time.Millisecond, maxTimeout)
}

func (p *params) maxBytes(def int) int {
	if p.MaxBytes <= 0 {
		return def
	}
	return min(p.MaxBytes, maxBytesCap)
}

func bound(v, def, hi int) int {
	if v <= 0 {
		return def
	}
	return min(v, hi)
}

func truncateUTF8(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

type ops struct {
	dt     *devtools
	dexopt *dexopt
}

type rootPeer struct{}

func (o *ops) call(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	var p params
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &failure{"bad_params", err.Error()}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout())
	defer cancel()
	switch method {
	case "ping":
		return struct{}{}, nil
	case "targets":
		return o.targets(ctx)
	case "navigate":
		return o.navigate(ctx, &p)
	case "snapshot":
		return o.snapshot(ctx, &p)
	case "dom":
		return o.dom(ctx, &p)
	case "html":
		return o.rawHTML(ctx, &p)
	case "forms":
		return o.forms(ctx, &p)
	case "cookies":
		return o.cookies(ctx, &p, false)
	case "cookies.clear":
		return o.cookies(ctx, &p, true)
	case "storage":
		return o.storage(ctx, &p)
	case "storage.clear":
		return o.storageClear(ctx, &p)
	case "dexopt.start":
		return o.dexopt.start(), nil
	case "dexopt.state":
		return o.dexopt.current(), nil
	case "dexopt.cancel":
		return o.dexopt.cancel(ctx)
	case "eval":
		if root, _ := ctx.Value(rootPeer{}).(bool); root {
			return nil, &failure{"disabled", "eval is accepted only from the system app, which owns its switch and audit"}
		}
		return o.eval(ctx, &p)
	}
	return nil, &failure{"unknown_method", "unknown method"}
}

func devtoolsFailure(ctx context.Context, err error) error {
	var f *failure
	if errors.As(err, &f) {
		return f
	}
	if ctx.Err() != nil {
		return &failure{"timeout", "the page did not answer in time"}
	}
	var c *cdpError
	if errors.As(err, &c) {
		return &failure{"devtools", c.Message}
	}
	return &failure{"unreachable", err.Error()}
}

func (o *ops) targets(ctx context.Context) (any, error) {
	t, failed, err := o.dt.targets(ctx)
	if err != nil {
		return nil, &failure{"internal", err.Error()}
	}
	type entry struct {
		Target
		Page string `json:"page"`
	}
	out := []entry{}
	for _, x := range t {
		out = append(out, entry{x, x.Page()})
	}
	if failed == nil {
		failed = []string{}
	}
	return map[string]any{"targets": out, "unreachable": failed}, nil
}

func allowedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "about":
		return raw == "about:blank"
	}
	return false
}

func (o *ops) navigate(ctx context.Context, p *params) (any, error) {
	page, err := p.page()
	if err != nil {
		return nil, err
	}
	if !allowedURL(p.URL) {
		return nil, &failure{"bad_params", "url: http, https or about:blank"}
	}
	s, t, err := o.dt.page(ctx, page)
	if err != nil {
		return nil, err
	}
	defer s.close()
	wait := p.Wait == nil || *p.Wait
	if wait {
		if err := s.call(ctx, "Page.enable", nil, nil); err != nil {
			return nil, devtoolsFailure(ctx, err)
		}
	}
	var r struct {
		FrameID   string `json:"frameId"`
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if err := s.call(ctx, "Page.navigate", map[string]any{"url": p.URL, "transitionType": "typed"}, &r); err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	if r.ErrorText != "" {
		return nil, &failure{"failed", r.ErrorText}
	}
	loaded := false
	if wait && r.LoaderID != "" {
		loaded = s.waitEvent(ctx, func(m message) bool { return m.Method == "Page.loadEventFired" }) == nil
	}
	return map[string]any{"page": t.Page(), "url": p.URL, "loaded": loaded || r.LoaderID == ""}, nil
}

func capture(ctx context.Context, s *session) ([]*document, error) {
	var raw json.RawMessage
	if err := s.call(ctx, "DOMSnapshot.captureSnapshot", map[string]any{"computedStyles": snapshotStyles}, &raw); err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	docs, err := parseSnapshot(raw)
	if err != nil {
		return nil, &failure{"too_large", err.Error()}
	}
	if len(docs) == 0 {
		return nil, &failure{"not_ready", "the page has no document"}
	}
	return docs, nil
}

func (o *ops) document(ctx context.Context, p *params) (*document, Target, error) {
	page, err := p.page()
	if err != nil {
		return nil, Target{}, err
	}
	s, t, err := o.dt.page(ctx, page)
	if err != nil {
		return nil, t, err
	}
	defer s.close()
	docs, err := capture(ctx, s)
	if err != nil {
		return nil, t, err
	}
	return docs[0], t, nil
}

func header(d *document, t Target) map[string]any {
	title := d.Title
	if title == "" {
		title = t.Title
	}
	return map[string]any{"page": t.Page(), "url": d.URL, "title": title}
}

func (o *ops) snapshot(ctx context.Context, p *params) (any, error) {
	switch p.Format {
	case "html-clean", "markdown", "text", "links", "images":
	case "":
		return nil, &failure{"bad_params", "format: required"}
	default:
		return nil, &failure{"bad_params", "format: html-clean, markdown, text, links or images"}
	}
	d, t, err := o.document(ctx, p)
	if err != nil {
		return nil, err
	}
	limit := p.maxBytes(defaultBytes)
	out := header(d, t)
	out["format"] = p.Format
	main := p.Main == nil || *p.Main
	var content string
	switch p.Format {
	case "html-clean":
		content = string(cleanHTML(d))
	case "markdown":
		content = (&mdRenderer{main: main}).render(d)
	case "text":
		content = (&mdRenderer{plain: true, main: main}).render(d)
	case "links":
		l, tr := links(d, bound(p.Max, 1000, 10000))
		l, tr2 := fitItems(l, limit)
		out["links"], out["truncated"] = l, tr || tr2
		return out, nil
	case "images":
		l, tr := images(d, bound(p.Max, 500, 5000))
		l, tr2 := fitItems(l, limit)
		out["images"], out["truncated"] = l, tr || tr2
		return out, nil
	}
	c, tr := truncateUTF8(content, limit)
	out["content"], out["bytes"], out["truncated"] = c, len(content), tr
	return out, nil
}

func fitItems[T any](items []T, limit int) ([]T, bool) {
	if items == nil {
		items = []T{}
	}
	size := 2
	for i, it := range items {
		b, _ := json.Marshal(it)
		size += len(b) + 1
		if size > limit {
			return items[:i], true
		}
	}
	return items, false
}

func (o *ops) dom(ctx context.Context, p *params) (any, error) {
	d, t, err := o.document(ctx, p)
	if err != nil {
		return nil, err
	}
	limit := p.maxBytes(defaultBytes)
	maxN := bound(p.MaxNodes, 5000, 50000)
	for {
		tree, n, tr := domTree(d, maxN, p.Hidden)
		b, _ := json.Marshal(tree)
		if len(b) <= limit || maxN <= 16 {
			out := header(d, t)
			out["root"], out["nodes"], out["truncated"] = json.RawMessage(b), n, tr || len(b) > limit
			if len(b) > limit {
				out["root"] = nil
			}
			return out, nil
		}
		maxN = int(math.Max(16, float64(maxN)/2))
	}
}

func (o *ops) forms(ctx context.Context, p *params) (any, error) {
	d, t, err := o.document(ctx, p)
	if err != nil {
		return nil, err
	}
	f, tr := forms(d, bound(p.Max, 500, 5000))
	f, tr2 := fitItems(f, p.maxBytes(defaultBytes))
	out := header(d, t)
	out["forms"], out["truncated"] = f, tr || tr2
	return out, nil
}

func (o *ops) eval(ctx context.Context, p *params) (any, error) {
	page, err := p.page()
	if err != nil {
		return nil, err
	}
	if p.Expression == "" || len(p.Expression) > 64<<10 {
		return nil, &failure{"bad_params", "expression: 1 byte to 64 KiB"}
	}
	s, t, err := o.dt.page(ctx, page)
	if err != nil {
		return nil, err
	}
	defer s.close()
	ms := p.timeout().Milliseconds() - 500
	var r struct {
		Result struct {
			Type        string          `json:"type"`
			Subtype     string          `json:"subtype"`
			Value       json.RawMessage `json:"value"`
			Unser       string          `json:"unserializableValue"`
			Description string          `json:"description"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Line      int    `json:"lineNumber"`
			Column    int    `json:"columnNumber"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": p.Expression, "returnByValue": true,
		"awaitPromise": true, "timeout": max(ms, 100), "userGesture": false}, &r); err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	limit := p.maxBytes(64 << 10)
	if limit > 1<<20 {
		limit = 1 << 20
	}
	out := map[string]any{"page": t.Page(), "url": t.URL, "type": r.Result.Type}
	if r.Result.Subtype != "" {
		out["subtype"] = r.Result.Subtype
	}
	if len(r.Result.Value) > 0 {
		if len(r.Result.Value) > limit {
			out["truncated"], out["valueBytes"] = true, len(r.Result.Value)
		} else {
			out["value"] = r.Result.Value
		}
	} else if r.Result.Unser != "" {
		out["value"] = r.Result.Unser
	}
	if r.Result.Description != "" && len(r.Result.Value) == 0 {
		d, _ := truncateUTF8(r.Result.Description, 4096)
		out["description"] = d
	}
	if e := r.Exception; e != nil {
		text := e.Text
		if e.Exception != nil && e.Exception.Description != "" {
			text = e.Exception.Description
		}
		text, _ = truncateUTF8(text, 4096)
		out["exception"] = map[string]any{"text": text, "line": e.Line, "column": e.Column}
	}
	return out, nil
}

func (o *ops) rawHTML(ctx context.Context, p *params) (any, error) {
	page, err := p.page()
	if err != nil {
		return nil, err
	}
	s, t, err := o.dt.page(ctx, page)
	if err != nil {
		return nil, err
	}
	defer s.close()
	var doc struct {
		Root struct {
			NodeID      int    `json:"nodeId"`
			DocumentURL string `json:"documentURL"`
		} `json:"root"`
	}
	if err := s.call(ctx, "DOM.getDocument", map[string]any{"depth": 0}, &doc); err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	var h struct {
		HTML string `json:"outerHTML"`
	}
	if err := s.call(ctx, "DOM.getOuterHTML", map[string]any{"nodeId": doc.Root.NodeID}, &h); err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	c, tr := truncateUTF8(h.HTML, p.maxBytes(defaultBytes))
	return map[string]any{"page": t.Page(), "url": doc.Root.DocumentURL, "title": t.Title, "format": "html", "content": c, "bytes": len(h.HTML), "truncated": tr}, nil
}
