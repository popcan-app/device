package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const maxHosts = 1000

func (o *ops) slotPage(ctx context.Context, slot string) (*session, Target, error) {
	if !slotPattern.MatchString(slot) {
		return nil, Target{}, &failure{"bad_params", "slot: required"}
	}
	list, err := o.dt.list(ctx, chromeSocket)
	if err != nil {
		return nil, Target{}, &failure{"unavailable", "the browser is not running"}
	}
	for _, t := range list {
		if t.Type != "page" || t.Slot != slot {
			continue
		}
		if s, err := o.dt.open(ctx, t.Browser, "/devtools/page/"+t.ID, maxMessage); err == nil {
			return s, t, nil
		}
	}
	return nil, Target{}, &failure{"not_found", "the browser has no open page in this session"}
}

func (o *ops) up(context.Context) (any, error) {
	all, err := o.dt.sockets()
	if err != nil {
		return nil, &failure{"internal", err.Error()}
	}
	return map[string]bool{"up": slices.Contains(all, chromeSocket)}, nil
}

func within(host, site string) bool {
	host = strings.ToLower(strings.TrimPrefix(host, "."))
	if name, port, ok := strings.Cut(host, ":"); ok && !strings.Contains(port, ":") {
		host = name
	}
	return host == site || strings.HasSuffix(host, "."+site)
}

func (o *ops) slotCookies(ctx context.Context, slot string) (*session, []cdpCookie, error) {
	s, _, err := o.slotPage(ctx, slot)
	if err != nil {
		return nil, nil, err
	}
	var r struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := s.call(ctx, "Storage.getCookies", nil, &r); err != nil {
		s.close()
		return nil, nil, devtoolsFailure(ctx, err)
	}
	return s, r.Cookies, nil
}

func cookieHost(c cdpCookie) string { return strings.ToLower(strings.TrimPrefix(c.Domain, ".")) }

func (o *ops) sessionSites(ctx context.Context, p *params) (any, error) {
	s, cookies, err := o.slotCookies(ctx, p.Slot)
	if err != nil {
		return nil, err
	}
	s.close()
	hosts := []string{}
	for _, c := range cookies {
		hosts = append(hosts, cookieHost(c))
	}
	slices.Sort(hosts)
	return map[string]any{"hosts": slices.Compact(hosts)}, nil
}

// sessionDelete has Chromium delete the profile of a session while it runs.
func (o *ops) sessionDelete(ctx context.Context, p *params) (any, error) {
	if !slotPattern.MatchString(p.Slot) {
		return nil, &failure{"bad_params", "slot: a session of the browser"}
	}
	body, err := json.Marshal(map[string]string{"slot": p.Slot})
	if err != nil {
		return nil, err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := o.askChromium(ctx, "delete", body, &out); err != nil {
		return nil, err
	}
	switch {
	case out.OK:
		return map[string]any{"deleted": true}, nil
	case out.Error == "no_slot":
		return map[string]any{"deleted": false}, nil
	case out.Error == "in_use":
		return nil, &failure{"in_use", "a window or a request still uses the session"}
	case out.Error == "bad_request":
		return nil, &failure{"bad_params", "the browser never deletes this session"}
	}
	return nil, &failure{"unavailable", "the browser could not delete the session"}
}

// sessionClear signs a session out of a site and its subdomains, or out of all of them without a site.
func (o *ops) sessionClear(ctx context.Context, p *params) (any, error) {
	s, cookies, err := o.slotCookies(ctx, p.Slot)
	if err != nil {
		return nil, err
	}
	defer s.close()
	site := strings.ToLower(p.Site)
	meant := func(host string) bool { return site == "" || within(host, site) }
	hosts := []string{}
	if site != "" {
		hosts = append(hosts, site)
	}
	deleted := 0
	for _, c := range cookies {
		if !meant(c.Domain) {
			continue
		}
		if site != "" {
			if err := deleteCookie(ctx, &scope{page: s}, c); err != nil {
				return nil, devtoolsFailure(ctx, err)
			}
		}
		deleted++
		hosts = append(hosts, cookieHost(c))
	}
	if site == "" {
		for _, m := range []string{"Network.clearBrowserCookies", "Network.clearBrowserCache"} {
			if err := s.call(ctx, m, nil, nil); err != nil {
				return nil, devtoolsFailure(ctx, err)
			}
		}
	}
	known, err := o.clearStorage(ctx, p.Slot, site)
	if err != nil {
		return nil, err
	}
	if known {
		return map[string]any{"cookies": deleted}, nil
	}
	for _, h := range p.Hosts {
		if meant(h) {
			hosts = append(hosts, strings.ToLower(h))
		}
	}
	slices.Sort(hosts)
	hosts = slices.Compact(hosts)
	for _, h := range hosts[:min(len(hosts), maxHosts)] {
		for _, scheme := range []string{"https://", "http://"} {
			if err := s.call(ctx, "Storage.clearDataForOrigin", map[string]any{"origin": scheme + h, "storageTypes": "all"}, nil); err != nil {
				return nil, devtoolsFailure(ctx, err)
			}
		}
	}
	return map[string]any{"cookies": deleted, "hosts": len(hosts)}, nil
}

// clearStorage has Chromium find what sites stored; false when it is too old for that.
func (o *ops) clearStorage(ctx context.Context, slot, site string) (bool, error) {
	ask := map[string]string{"slot": slot}
	if site != "" {
		ask["site"] = site
	}
	body, err := json.Marshal(ask)
	if err != nil {
		return false, err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	var f *failure
	if err := o.askChromium(ctx, "clear", body, &out); errors.As(err, &f) && f.Code == "unsupported" {
		return false, nil
	} else if err != nil {
		return false, err
	}
	switch {
	case out.OK:
		return true, nil
	case out.Error == "bad_request":
		return false, &failure{"bad_params", "site: a host name"}
	case out.Error == "no_slot":
		return false, &failure{"not_found", "the browser has no such session"}
	}
	return false, &failure{"unavailable", "the browser could not clear the session"}
}

func (o *ops) sessionClose(ctx context.Context, p *params) (any, error) {
	if !slotPattern.MatchString(p.Slot) {
		return nil, &failure{"bad_params", "slot: required"}
	}
	list, err := o.dt.list(ctx, chromeSocket)
	if err != nil {
		return nil, &failure{"unavailable", "the browser is not running"}
	}
	closed := 0
	for _, t := range list {
		if t.Slot != p.Slot || t.Type != "page" {
			continue
		}
		resp, err := o.dt.httpClient(chromeSocket).Get("http://localhost/json/close/" + t.ID)
		if err != nil {
			return nil, &failure{"unavailable", "the browser went away"}
		}
		resp.Body.Close()
		closed++
	}
	return map[string]int{"closed": closed}, nil
}
