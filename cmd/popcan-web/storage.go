package main

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strings"
)

const maxCookies = 2000

type cdpCookie struct {
	Name         string          `json:"name"`
	Value        string          `json:"value"`
	Domain       string          `json:"domain"`
	Path         string          `json:"path"`
	Expires      float64         `json:"expires"`
	Size         int             `json:"size"`
	HTTPOnly     bool            `json:"httpOnly"`
	Secure       bool            `json:"secure"`
	Session      bool            `json:"session"`
	SameSite     string          `json:"sameSite,omitempty"`
	PartitionKey json.RawMessage `json:"partitionKey,omitempty"`
}

type Cookie struct {
	Name        string  `json:"name"`
	Value       *string `json:"value,omitempty"`
	Domain      string  `json:"domain"`
	Path        string  `json:"path"`
	Expires     int64   `json:"expires,omitempty"`
	Session     bool    `json:"session"`
	HTTPOnly    bool    `json:"httpOnly"`
	Secure      bool    `json:"secure"`
	SameSite    string  `json:"sameSite,omitempty"`
	Size        int     `json:"size"`
	Partitioned bool    `json:"partitioned,omitempty"`
}

func origin(raw string) (string, string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", false
	}
	return u.Scheme + "://" + u.Host, u.Hostname(), true
}

func domainMatches(cookieDomain, host string) bool {
	d := strings.ToLower(strings.TrimPrefix(cookieDomain, "."))
	host = strings.ToLower(host)
	return d == host || strings.HasSuffix(host, "."+d) || strings.HasSuffix(d, "."+host)
}

type scope struct {
	page    *session
	browser *session
	target  Target
	origin  string
	host    string
}

func (s *scope) close() {
	if s.page != nil {
		s.page.close()
	}
	if s.browser != nil {
		s.browser.close()
	}
}

func (o *ops) scope(ctx context.Context, p *params, needPage bool) (*scope, error) {
	if p.Page != "" || p.Target != "" {
		page, _ := p.page()
		ps, t, err := o.dt.page(ctx, page)
		if err != nil {
			return nil, err
		}
		sc := &scope{page: ps, target: t}
		var ok bool
		if sc.origin, sc.host, ok = origin(t.URL); !ok {
			ps.close()
			return nil, &failure{"bad_params", "the page is not an http or https page"}
		}
		return sc, nil
	}
	if p.Site == "" {
		return nil, &failure{"bad_params", "page or site: required"}
	}
	org, host, ok := origin(p.Site)
	if !ok {
		return nil, &failure{"bad_params", "site: an http or https URL"}
	}
	browser := p.Browser
	if browser == "" {
		browser = chromeSocket
	}
	var bs *session
	var err error
	if browser == chromeSocket && p.Slot != "" {
		if ps, t, err := o.slotPage(ctx, p.Slot); err == nil {
			if needPage {
				return &scope{page: ps, browser: ps, target: t, origin: org, host: host}, nil
			}
			return &scope{browser: ps, target: t, origin: org, host: host}, nil
		}
	}
	bs, err = o.dt.browser(ctx, browser)
	if err != nil {
		return nil, err
	}
	sc := &scope{browser: bs, origin: org, host: host}
	if needPage {
		list, err := o.dt.list(ctx, browser)
		if err == nil {
			for _, t := range list {
				if t.Type == "page" {
					if ps, err := o.dt.open(ctx, t.Browser, "/devtools/page/"+t.ID, maxMessage); err == nil {
						sc.page, sc.target = ps, t
						break
					}
				}
			}
		}
		if sc.page == nil {
			bs.close()
			return nil, &failure{"not_found", "the browser has no open page to reach the site through"}
		}
	}
	return sc, nil
}

func (s *scope) any() *session {
	if s.page != nil {
		return s.page
	}
	return s.browser
}

func (o *ops) cookies(ctx context.Context, p *params, clear bool) (any, error) {
	if p.Name != "" && len(p.Name) > 4096 {
		return nil, &failure{"bad_params", "name: at most 4096 bytes"}
	}
	sc, err := o.scope(ctx, p, false)
	if err != nil {
		return nil, err
	}
	defer sc.close()
	var r struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if sc.browser == nil {
		err = sc.page.call(ctx, "Network.getCookies", nil, &r)
	} else {
		err = sc.browser.call(ctx, "Storage.getCookies", nil, &r)
		kept := r.Cookies[:0]
		for _, c := range r.Cookies {
			if domainMatches(c.Domain, sc.host) {
				kept = append(kept, c)
			}
		}
		r.Cookies = kept
	}
	if err != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	if p.Name != "" {
		r.Cookies = slices.DeleteFunc(r.Cookies, func(c cdpCookie) bool { return c.Name != p.Name })
	}
	if len(r.Cookies) > maxCookies {
		r.Cookies = r.Cookies[:maxCookies]
	}
	if clear {
		n := 0
		for _, c := range r.Cookies {
			if err := deleteCookie(ctx, sc, c); err != nil {
				return nil, devtoolsFailure(ctx, err)
			}
			n++
		}
		return map[string]any{"origin": sc.origin, "deleted": n}, nil
	}
	values := p.Values == nil || *p.Values
	out := []Cookie{}
	for _, c := range r.Cookies {
		k := Cookie{Name: c.Name, Domain: c.Domain, Path: c.Path, Session: c.Session, HTTPOnly: c.HTTPOnly, Secure: c.Secure,
			SameSite: c.SameSite, Size: c.Size, Partitioned: len(c.PartitionKey) > 0 && string(c.PartitionKey) != "null"}
		if !c.Session && c.Expires > 0 {
			k.Expires = int64(math.Round(c.Expires))
		}
		if values {
			v := c.Value
			k.Value = &v
		}
		out = append(out, k)
	}
	out, tr := fitItems(out, p.maxBytes(defaultBytes))
	return map[string]any{"origin": sc.origin, "cookies": out, "truncated": tr}, nil
}

func deleteCookie(ctx context.Context, sc *scope, c cdpCookie) error {
	if sc.browser == nil {
		args := map[string]any{"name": c.Name, "domain": c.Domain, "path": c.Path}
		if len(c.PartitionKey) > 0 && string(c.PartitionKey) != "null" {
			args["partitionKey"] = c.PartitionKey
		}
		return sc.page.call(ctx, "Network.deleteCookies", args, nil)
	}
	ck := map[string]any{"name": c.Name, "value": "", "domain": c.Domain, "path": c.Path, "secure": c.Secure,
		"httpOnly": c.HTTPOnly, "expires": 1}
	if c.SameSite != "" {
		ck["sameSite"] = c.SameSite
	}
	if len(c.PartitionKey) > 0 && string(c.PartitionKey) != "null" {
		ck["partitionKey"] = c.PartitionKey
	}
	return sc.browser.call(ctx, "Storage.setCookies", map[string]any{"cookies": []any{ck}}, nil)
}

type storageItem struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Truncated bool   `json:"truncated,omitempty"`
}

func domStorage(ctx context.Context, s *session, org string, local bool, valueMax, limit int) ([]storageItem, bool, error) {
	var r struct {
		Entries [][]string `json:"entries"`
	}
	err := s.call(ctx, "DOMStorage.getDOMStorageItems", map[string]any{"storageId": map[string]any{"storageKey": org + "/", "isLocalStorage": local}}, &r)
	if err != nil {
		err = s.call(ctx, "DOMStorage.getDOMStorageItems", map[string]any{"storageId": map[string]any{"securityOrigin": org, "isLocalStorage": local}}, &r)
	}
	if err != nil {
		return nil, false, err
	}
	out := []storageItem{}
	size := 0
	for _, e := range r.Entries {
		if len(e) != 2 {
			continue
		}
		it := storageItem{Key: e[0], Value: e[1]}
		it.Key, _ = truncateUTF8(it.Key, 1024)
		it.Value, it.Truncated = truncateUTF8(it.Value, valueMax)
		size += len(it.Key) + len(it.Value) + 32
		if size > limit {
			return out, true, nil
		}
		out = append(out, it)
	}
	return out, false, nil
}

func (o *ops) storage(ctx context.Context, p *params) (any, error) {
	sc, err := o.scope(ctx, p, true)
	if err != nil {
		return nil, err
	}
	defer sc.close()
	limit := p.maxBytes(defaultBytes)
	valueMax := bound(p.ValueMax, 4096, 1<<20)
	out := map[string]any{"origin": sc.origin}
	truncated := false
	if sc.page != nil {
		_ = sc.page.call(ctx, "DOMStorage.enable", nil, nil)
		if local, tr, err := domStorage(ctx, sc.page, sc.origin, true, valueMax, limit); err == nil {
			out["localStorage"] = local
			truncated = truncated || tr
		}
		if sc.browser == nil {
			if sess, tr, err := domStorage(ctx, sc.page, sc.origin, false, valueMax, limit); err == nil {
				out["sessionStorage"] = sess
				truncated = truncated || tr
			}
		}
		if dbs, err := indexedDB(ctx, sc.page, sc.origin); err == nil {
			out["indexedDB"] = dbs
		}
		var caches struct {
			Caches []struct {
				Name string `json:"cacheName"`
			} `json:"caches"`
		}
		if err := sc.page.call(ctx, "CacheStorage.requestCacheNames", map[string]any{"storageKey": sc.origin + "/"}, &caches); err == nil {
			names := []string{}
			for _, c := range caches.Caches {
				names = append(names, c.Name)
			}
			out["cacheStorage"] = names
		}
	}
	var usage struct {
		Usage     float64 `json:"usage"`
		Quota     float64 `json:"quota"`
		Breakdown []struct {
			Type  string  `json:"storageType"`
			Usage float64 `json:"usage"`
		} `json:"usageBreakdown"`
	}
	if err := sc.any().call(ctx, "Storage.getUsageAndQuota", map[string]any{"origin": sc.origin}, &usage); err == nil {
		b := map[string]int64{}
		for _, x := range usage.Breakdown {
			if x.Usage > 0 {
				b[x.Type] = int64(x.Usage)
			}
		}
		out["usage"] = map[string]any{"bytes": int64(usage.Usage), "quota": int64(usage.Quota), "byType": b}
	} else if ctx.Err() != nil {
		return nil, devtoolsFailure(ctx, err)
	}
	out["truncated"] = truncated
	return out, nil
}

type idb struct {
	Name    string   `json:"name"`
	Version float64  `json:"version"`
	Stores  []string `json:"stores"`
}

func indexedDB(ctx context.Context, s *session, org string) ([]idb, error) {
	var names struct {
		Names []string `json:"databaseNames"`
	}
	key := map[string]any{"storageKey": org + "/"}
	if err := s.call(ctx, "IndexedDB.requestDatabaseNames", key, &names); err != nil {
		key = map[string]any{"securityOrigin": org}
		if err := s.call(ctx, "IndexedDB.requestDatabaseNames", key, &names); err != nil {
			return nil, err
		}
	}
	out := []idb{}
	for i, n := range names.Names {
		if i >= 50 {
			break
		}
		db := idb{Name: n, Stores: []string{}}
		args := map[string]any{"databaseName": n}
		for k, v := range key {
			args[k] = v
		}
		var r struct {
			DB struct {
				Version float64 `json:"version"`
				Stores  []struct {
					Name string `json:"name"`
				} `json:"objectStores"`
			} `json:"databaseWithObjectStores"`
		}
		if s.call(ctx, "IndexedDB.requestDatabase", args, &r) == nil {
			db.Version = r.DB.Version
			for _, st := range r.DB.Stores {
				db.Stores = append(db.Stores, st.Name)
			}
		}
		out = append(out, db)
	}
	return out, nil
}

var storageTypes = map[string]bool{"local_storage": true, "session_storage": true, "indexeddb": true, "cache_storage": true,
	"service_workers": true, "cookies": true, "file_systems": true, "websql": true, "shader_cache": true}

var defaultClear = []string{"local_storage", "session_storage", "indexeddb", "cache_storage", "service_workers", "file_systems", "websql"}

func (o *ops) storageClear(ctx context.Context, p *params) (any, error) {
	types := p.Types
	if len(types) == 0 {
		types = defaultClear
	}
	if slices.Contains(types, "all") {
		types = append(slices.Clone(defaultClear), "cookies", "shader_cache")
	}
	session := false
	var cdpTypes []string
	for _, t := range types {
		if !storageTypes[t] {
			return nil, &failure{"bad_params", "types: local_storage, session_storage, indexeddb, cache_storage, service_workers, cookies, file_systems, websql, shader_cache or all"}
		}
		if t == "session_storage" {
			session = true
			continue
		}
		if !slices.Contains(cdpTypes, t) {
			cdpTypes = append(cdpTypes, t)
		}
	}
	sc, err := o.scope(ctx, p, true)
	if err != nil {
		return nil, err
	}
	defer sc.close()
	if len(cdpTypes) > 0 {
		if err := sc.any().call(ctx, "Storage.clearDataForOrigin", map[string]any{"origin": sc.origin, "storageTypes": strings.Join(cdpTypes, ",")}, nil); err != nil {
			return nil, devtoolsFailure(ctx, err)
		}
	}
	cleared := cdpTypes
	if session && sc.browser == nil && sc.page != nil {
		_ = sc.page.call(ctx, "DOMStorage.enable", nil, nil)
		err := sc.page.call(ctx, "DOMStorage.clear", map[string]any{"storageId": map[string]any{"storageKey": sc.origin + "/", "isLocalStorage": false}}, nil)
		if err != nil {
			err = sc.page.call(ctx, "DOMStorage.clear", map[string]any{"storageId": map[string]any{"securityOrigin": sc.origin, "isLocalStorage": false}}, nil)
		}
		if err != nil {
			return nil, devtoolsFailure(ctx, err)
		}
		cleared = append(cleared, "session_storage")
	}
	if cleared == nil {
		cleared = []string{}
	}
	return map[string]any{"origin": sc.origin, "cleared": cleared}, nil
}
