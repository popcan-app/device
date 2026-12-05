package main

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

var dropTags = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true, "link": true, "meta": true, "base": true,
	"head": true, "svg": true, "math": true, "canvas": true, "object": true, "embed": true, "param": true,
	"source": true, "track": true, "dialog": true, "slot": true, "frame": true, "frameset": true, "portal": true,
}

var keepAttrs = map[string]bool{
	"href": true, "src": true, "alt": true, "title": true, "lang": true, "dir": true, "role": true,
	"aria-label": true, "colspan": true, "rowspan": true, "headers": true, "scope": true, "datetime": true,
	"cite": true, "type": true, "name": true, "value": true, "placeholder": true, "for": true, "action": true,
	"method": true, "checked": true, "selected": true, "disabled": true, "required": true, "multiple": true,
	"label": true, "open": true, "start": true, "reversed": true, "poster": true, "controls": true,
	"readonly": true, "min": true, "max": true, "step": true, "maxlength": true, "pattern": true,
}

var idTags = map[string]bool{"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"input": true, "select": true, "textarea": true, "form": true, "section": true}

var urlAttrs = map[string]bool{"href": true, "src": true, "action": true, "poster": true, "cite": true}

var trackingParams = []string{"utm_", "fbclid", "gclid", "dclid", "gbraid", "wbraid", "msclkid", "mc_cid", "mc_eid",
	"yclid", "_hsenc", "_hsmi", "igshid", "mkt_tok", "_ga", "_gl", "oly_anon_id", "oly_enc_id", "vero_id"}

func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "javascript", "vbscript":
		return ""
	case "data":
		if len(raw) > 128 {
			return raw[:strings.IndexByte(raw, ',')+1]
		}
		return raw
	}
	if u.RawQuery == "" {
		return raw
	}
	q := u.Query()
	changed := false
	for k := range q {
		lk := strings.ToLower(k)
		for _, p := range trackingParams {
			if lk == p || (strings.HasSuffix(p, "_") && strings.HasPrefix(lk, p)) {
				q.Del(k)
				changed = true
				break
			}
		}
	}
	if !changed {
		return raw
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func sensitiveField(n *node) bool {
	t := strings.ToLower(n.get("type"))
	if t == "password" {
		return true
	}
	ac := strings.ToLower(n.get("autocomplete"))
	return strings.Contains(ac, "cc-") || strings.Contains(ac, "one-time-code") || strings.Contains(ac, "current-password") || strings.Contains(ac, "new-password")
}

func fieldValue(n *node) (string, bool) {
	if sensitiveField(n) {
		return "", false
	}
	if n.Value != nil {
		return *n.Value, true
	}
	if n.Tag == "textarea" {
		return rawText(n), true
	}
	if v, ok := n.attr("value"); ok {
		return v, true
	}
	return "", false
}

func cleanHTML(d *document) []byte {
	root := &html.Node{Type: html.DocumentNode}
	root.AppendChild(&html.Node{Type: html.DoctypeNode, Data: "html"})
	h := &html.Node{Type: html.ElementNode, Data: "html"}
	if d.Language != "" {
		h.Attr = append(h.Attr, html.Attribute{Key: "lang", Val: d.Language})
	} else if e := element(d.Root, "html"); e != nil && e.get("lang") != "" {
		h.Attr = append(h.Attr, html.Attribute{Key: "lang", Val: e.get("lang")})
	}
	root.AppendChild(h)
	head := &html.Node{Type: html.ElementNode, Data: "head"}
	h.AppendChild(head)
	meta := &html.Node{Type: html.ElementNode, Data: "meta", Attr: []html.Attribute{{Key: "charset", Val: "utf-8"}}}
	head.AppendChild(meta)
	if d.Title != "" {
		t := &html.Node{Type: html.ElementNode, Data: "title"}
		t.AppendChild(&html.Node{Type: html.TextNode, Data: d.Title})
		head.AppendChild(t)
	}
	body := &html.Node{Type: html.ElementNode, Data: "body"}
	h.AppendChild(body)
	if b := element(d.Root, "body"); b != nil {
		for _, c := range b.Children {
			cleanInto(body, c, false)
		}
	} else {
		cleanInto(body, d.Root, false)
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, root); err != nil {
		return nil
	}
	return buf.Bytes()
}

func cleanInto(parent *html.Node, n *node, pre bool) {
	switch n.Type {
	case 3:
		if n.Laid && n.Shown {
			t := n.Text
			if !pre {
				t = collapseSpace(t)
			}
			if t != "" {
				parent.AppendChild(&html.Node{Type: html.TextNode, Data: t})
			}
		}
		return
	case 9, 11:
		for _, c := range n.Children {
			cleanInto(parent, c, pre)
		}
		return
	case 1:
	default:
		return
	}
	if dropTags[n.Tag] || strings.Contains(n.Tag, ":") || !n.visible() {
		return
	}
	if n.Tag == "input" && strings.ToLower(n.get("type")) == "hidden" {
		return
	}
	if n.Tag == "iframe" {
		if n.Frame == nil {
			return
		}
		div := &html.Node{Type: html.ElementNode, Data: "div", Attr: []html.Attribute{{Key: "data-frame", Val: cleanURL(n.Frame.URL)}}}
		parent.AppendChild(div)
		if b := element(n.Frame.Root, "body"); b != nil {
			for _, c := range b.Children {
				cleanInto(div, c, false)
			}
		}
		return
	}
	tag := n.Tag
	if !validTag(tag) {
		tag = "div"
	}
	e := &html.Node{Type: html.ElementNode, Data: tag}
	for _, a := range n.Attrs {
		k, v := a[0], a[1]
		switch {
		case k == "id" && idTags[tag]:
		case !keepAttrs[k]:
			continue
		}
		if k == "value" && (tag == "input" || tag == "textarea") || k == "checked" || k == "selected" {
			continue
		}
		if urlAttrs[k] {
			v = cleanURL(n.Doc.resolve(v))
			if v == "" {
				continue
			}
		}
		if k == "src" && tag == "img" && n.Source != "" {
			v = cleanURL(n.Source)
		}
		e.Attr = append(e.Attr, html.Attribute{Key: k, Val: v})
	}
	if tag == "img" && n.Source != "" && !hasAttr(e, "src") {
		e.Attr = append(e.Attr, html.Attribute{Key: "src", Val: cleanURL(n.Source)})
	}
	if tag == "input" || tag == "textarea" {
		if v, ok := fieldValue(n); ok && v != "" {
			if tag == "input" {
				e.Attr = append(e.Attr, html.Attribute{Key: "value", Val: v})
			} else {
				e.AppendChild(&html.Node{Type: html.TextNode, Data: v})
			}
		}
		if n.Checked {
			e.Attr = append(e.Attr, html.Attribute{Key: "checked"})
		}
	}
	parent.AppendChild(e)
	if tag == "textarea" {
		return
	}
	if tag == "select" {
		for _, o := range optionsOf(n) {
			opt := &html.Node{Type: html.ElementNode, Data: "option", Attr: []html.Attribute{{Key: "value", Val: o.Value}}}
			if o.Selected {
				opt.Attr = append(opt.Attr, html.Attribute{Key: "selected"})
			}
			opt.AppendChild(&html.Node{Type: html.TextNode, Data: o.Text})
			e.AppendChild(opt)
		}
		return
	}
	for _, c := range n.Children {
		cleanInto(e, c, pre || tag == "pre")
	}
	if e.FirstChild == nil && emptyDroppable[tag] {
		parent.RemoveChild(e)
	}
}

var emptyDroppable = map[string]bool{"div": true, "span": true, "p": true, "section": true, "li": true, "ul": true, "ol": true,
	"a": true, "b": true, "i": true, "em": true, "strong": true, "small": true, "font": true, "center": true, "article": true,
	"aside": true, "header": true, "footer": true, "nav": true, "main": true, "figure": true, "label": true}

func validTag(t string) bool {
	if t == "" || len(t) > 32 {
		return false
	}
	for i, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' && i > 0 || r == '-' && i > 0) {
			return false
		}
	}
	return !strings.Contains(t, "-")
}

func collapseSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

func hasAttr(e *html.Node, k string) bool {
	for _, a := range e.Attr {
		if a.Key == k {
			return true
		}
	}
	return false
}
