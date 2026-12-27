package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const (
	fetchTimeout     = 30 * time.Second
	maxFetchTimeout  = 2 * time.Minute
	fetchGrace       = 2 * time.Second
	maxFetchBody     = 512 << 10
	maxFetchAnswer   = 1 << 20
	maxFetchResponse = 4 << 20
)

type fetchRequest struct {
	URL        string            `json:"url"`
	Method     string            `json:"method,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	Slot       string            `json:"slot"`
	AllowHosts []string          `json:"allowHosts"`
	DenyHosts  []string          `json:"denyHosts,omitempty"`
	MaxBytes   int               `json:"maxBytes,omitempty"`
	TimeoutMs  int               `json:"timeoutMs,omitempty"`
}

type fetched struct {
	Status    int               `json:"status"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	Truncated bool              `json:"truncated"`
}

var fetchErrors = map[string]string{
	"bad_request":  "the browser does not send such a request: https only, no header a page may not set, no body with GET or HEAD",
	"no_slot":      "the browser has no such session; opening a page in it makes one",
	"host_refused": "the address or one it redirects to is not allowed",
	"timeout":      "the site did not answer in time",
	"too_large":    "the body is larger than 512 KiB",
	"network":      "the site could not be reached, or its answer broke off",
}

func fetchFailure(code string) error { return &failure{code, fetchErrors[code]} }

func (o *ops) fetch(ctx context.Context, raw json.RawMessage) (any, error) {
	var req fetchRequest
	if json.Unmarshal(raw, &req) != nil || !slotPattern.MatchString(req.Slot) || len(req.AllowHosts) == 0 {
		return nil, fetchFailure("bad_request")
	}
	if base64.StdEncoding.DecodedLen(len(req.Body)) > maxFetchBody+2 {
		return nil, fetchFailure("too_large")
	}
	limit := fetchTimeout
	if req.TimeoutMs > 0 {
		limit = min(time.Duration(req.TimeoutMs)*time.Millisecond, maxFetchTimeout)
	}
	req.TimeoutMs = int(limit.Milliseconds())
	req.MaxBytes = bound(req.MaxBytes, maxFetchAnswer, maxFetchAnswer)
	ctx, cancel := context.WithTimeout(ctx, limit+fetchGrace)
	defer cancel()

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fetchFailure("bad_request")
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		fetched
	}
	if err := o.askChromium(ctx, "fetch", body, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		if fetchErrors[out.Error] == "" {
			return nil, &failure{"unavailable", "the browser gave no reason"}
		}
		return nil, fetchFailure(out.Error)
	}
	return out.fetched, nil
}

// askChromium sends one of Popcan's own requests to Chromium.
func (o *ops) askChromium(ctx context.Context, what string, body []byte, out any) error {
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/json/popcan/"+what, bytes.NewReader(body))
	if err != nil {
		return err
	}
	post.Header.Set("Content-Type", "application/json")
	resp, err := o.dt.httpClient(chromeSocket).Do(post)
	if err != nil {
		return unanswered(ctx)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return &failure{"unsupported", "this browser does not know the request " + what}
	default:
		return &failure{"unavailable", "the browser refused the request: " + resp.Status}
	}
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchResponse+1))
	if err != nil {
		return unanswered(ctx)
	}
	if len(answer) > maxFetchResponse || json.Unmarshal(answer, out) != nil {
		return &failure{"unavailable", "the browser's answer can't be read"}
	}
	return nil
}

func unanswered(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fetchFailure("timeout")
	}
	return &failure{"unavailable", "the browser is not running or went away"}
}
