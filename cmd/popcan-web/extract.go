package main

import (
	"math"
	"strings"
)

type Link struct {
	URL     string `json:"url"`
	Text    string `json:"text"`
	Title   string `json:"title,omitempty"`
	Rel     string `json:"rel,omitempty"`
	Visible bool   `json:"visible"`
	Frame   string `json:"frame,omitempty"`
}

type Image struct {
	URL     string `json:"url,omitempty"`
	Inline  bool   `json:"inline,omitempty"`
	Alt     string `json:"alt"`
	Title   string `json:"title,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Visible bool   `json:"visible"`
	Frame   string `json:"frame,omitempty"`
}

type Option struct {
	Value    string `json:"value"`
	Text     string `json:"text"`
	Selected bool   `json:"selected,omitempty"`
}

type Field struct {
	Tag          string   `json:"tag"`
	Type         string   `json:"type,omitempty"`
	Name         string   `json:"name,omitempty"`
	ID           string   `json:"id,omitempty"`
	Label        string   `json:"label,omitempty"`
	Placeholder  string   `json:"placeholder,omitempty"`
	Value        *string  `json:"value,omitempty"`
	ValueOmitted bool     `json:"valueOmitted,omitempty"`
	Checked      *bool    `json:"checked,omitempty"`
	Required     bool     `json:"required,omitempty"`
	Disabled     bool     `json:"disabled,omitempty"`
	ReadOnly     bool     `json:"readOnly,omitempty"`
	Multiple     bool     `json:"multiple,omitempty"`
	Autocomplete string   `json:"autocomplete,omitempty"`
	Options      []Option `json:"options,omitempty"`
	Visible      bool     `json:"visible"`
}

type Form struct {
	Action     string  `json:"action,omitempty"`
	Method     string  `json:"method,omitempty"`
	Name       string  `json:"name,omitempty"`
	ID         string  `json:"id,omitempty"`
	Standalone bool    `json:"standalone,omitempty"`
	Frame      string  `json:"frame,omitempty"`
	Fields     []Field `json:"fields"`
}

func walkAll(d *document, fn func(*node, string)) {
	main := d
	var walk func(*node, *document)
	walk = func(n *node, doc *document) {
		frame := ""
		if doc != main {
			frame = doc.URL
		}
		fn(n, frame)
		for _, c := range n.Children {
			walk(c, doc)
		}
		if n.Frame != nil {
			walk(n.Frame.Root, n.Frame)
		}
	}
	walk(d.Root, d)
}

func innerText(n *node) string {
	r := &mdRenderer{plain: true}
	return tidy(strings.ReplaceAll(r.inlineChildren(n), "\n", " "))
}

func shown(n *node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.Type == 1 && (p.has("hidden") || p.get("aria-hidden") == "true") {
			return false
		}
	}
	return n.Laid && n.Shown && (len(n.Box) < 4 || n.Box[2] > 0 && n.Box[3] > 0)
}

func links(d *document, max int) ([]Link, bool) {
	var out []Link
	truncated := false
	walkAll(d, func(n *node, frame string) {
		if n.Type != 1 || (n.Tag != "a" && n.Tag != "area") || truncated {
			return
		}
		h, ok := n.attr("href")
		if !ok {
			return
		}
		u := cleanURL(n.Doc.resolve(h))
		if u == "" {
			return
		}
		if len(out) >= max {
			truncated = true
			return
		}
		t := innerText(n)
		if t == "" {
			t = collapseSpace(firstNonEmpty(n.get("aria-label"), n.get("title"), n.get("alt")))
			if t == "" {
				walkAll(&document{Root: n}, func(c *node, _ string) {
					if t == "" && c.Type == 1 && c.Tag == "img" {
						t = collapseSpace(c.get("alt"))
					}
				})
			}
		}
		out = append(out, Link{URL: u, Text: strings.TrimSpace(t), Title: n.get("title"), Rel: n.get("rel"), Visible: n.visible() && anyShown(n), Frame: frame})
	})
	return out, truncated
}

func anyShown(n *node) bool {
	if shown(n) {
		return true
	}
	for _, c := range n.Children {
		if anyShown(c) {
			return true
		}
	}
	return false
}

func images(d *document, max int) ([]Image, bool) {
	var out []Image
	truncated := false
	walkAll(d, func(n *node, frame string) {
		if n.Type != 1 || truncated {
			return
		}
		if n.Tag != "img" && !(n.Tag == "input" && strings.EqualFold(n.get("type"), "image")) {
			return
		}
		src := n.Source
		if src == "" {
			src = n.Doc.resolve(n.get("src"))
		}
		src = cleanURL(src)
		if src == "" && n.get("alt") == "" {
			return
		}
		if len(out) >= max {
			truncated = true
			return
		}
		img := Image{URL: src, Alt: collapseSpace(n.get("alt")), Title: n.get("title"), Visible: shown(n), Frame: frame}
		if strings.HasPrefix(src, "data:") {
			img.Inline = true
		}
		if len(n.Box) == 4 {
			img.Width, img.Height = int(math.Round(n.Box[2])), int(math.Round(n.Box[3]))
		}
		out = append(out, img)
	})
	return out, truncated
}

func labelFor(n *node, labels map[string]string) string {
	if v := collapseSpace(n.get("aria-label")); strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	if ids := strings.Fields(n.get("aria-labelledby")); len(ids) > 0 {
		var parts []string
		for _, id := range ids {
			if t := labels["#"+id]; t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " ")
		}
	}
	if id := n.get("id"); id != "" {
		if t := labels[id]; t != "" {
			return t
		}
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == 1 && p.Tag == "label" {
			return strings.TrimSpace(textExcept(p, n))
		}
	}
	if n.Tag == "button" {
		return innerText(n)
	}
	if t := strings.ToLower(n.get("type")); t == "submit" || t == "button" || t == "reset" {
		return n.get("value")
	}
	return strings.TrimSpace(collapseSpace(n.get("title")))
}

func textExcept(n, skip *node) string {
	var b strings.Builder
	var walk func(*node)
	walk = func(c *node) {
		if c == skip || (c.Type == 1 && (c.Tag == "select" || c.Tag == "textarea" || c.Tag == "script" || c.Tag == "style")) {
			return
		}
		if c.Type == 3 {
			b.WriteString(c.Text)
			b.WriteByte(' ')
		}
		for _, k := range c.Children {
			walk(k)
		}
	}
	walk(n)
	return tidy(b.String())
}

func forms(d *document, maxFields int) ([]Form, bool) {
	labels := map[string]string{}
	walkAll(d, func(n *node, _ string) {
		if n.Type != 1 {
			return
		}
		if n.Tag == "label" && n.get("for") != "" {
			labels[n.get("for")] = textExcept(n, nil)
		}
		if id := n.get("id"); id != "" {
			if _, ok := labels["#"+id]; !ok {
				labels["#"+id] = textExcept(n, nil)
			}
		}
	})
	var out []Form
	byNode := map[*node]int{}
	byID := map[string]int{}
	standalone := -1
	count := 0
	truncated := false
	formOf := func(n *node, frame string) int {
		if ref := n.get("form"); ref != "" {
			if i, ok := byID[ref]; ok {
				return i
			}
		}
		for p := n.Parent; p != nil; p = p.Parent {
			if i, ok := byNode[p]; ok {
				return i
			}
		}
		if standalone < 0 {
			out = append(out, Form{Standalone: true, Frame: frame})
			standalone = len(out) - 1
		}
		return standalone
	}
	walkAll(d, func(n *node, frame string) {
		if n.Type != 1 || truncated {
			return
		}
		switch n.Tag {
		case "form":
			action := n.Doc.URL
			if a, ok := n.attr("action"); ok && strings.TrimSpace(a) != "" {
				action = n.Doc.resolve(a)
			}
			m := strings.ToLower(n.get("method"))
			if m == "" {
				m = "get"
			}
			out = append(out, Form{Action: cleanURL(action), Method: m, Name: n.get("name"), ID: n.get("id"), Frame: frame, Fields: []Field{}})
			byNode[n] = len(out) - 1
			if id := n.get("id"); id != "" {
				byID[id] = len(out) - 1
			}
			return
		case "input", "select", "textarea", "button":
		default:
			return
		}
		if count >= maxFields {
			truncated = true
			return
		}
		count++
		f := Field{Tag: n.Tag, Name: n.get("name"), ID: n.get("id"), Placeholder: n.get("placeholder"),
			Required: n.has("required"), Disabled: n.has("disabled"), ReadOnly: n.has("readonly"), Multiple: n.has("multiple"),
			Autocomplete: n.get("autocomplete"), Visible: shown(n)}
		switch n.Tag {
		case "input":
			f.Type = strings.ToLower(n.get("type"))
			if f.Type == "" {
				f.Type = "text"
			}
			if f.Type == "checkbox" || f.Type == "radio" {
				c := n.Checked
				f.Checked = &c
			}
		case "button":
			f.Type = strings.ToLower(n.get("type"))
			if f.Type == "" {
				f.Type = "submit"
			}
		case "select":
			for _, o := range optionsOf(n) {
				f.Options = append(f.Options, o)
				if o.Selected && !f.Multiple {
					v := o.Value
					f.Value = &v
				}
			}
		}
		f.Label = labelFor(n, labels)
		if n.Tag != "select" && n.Tag != "button" {
			if v, ok := fieldValue(n); ok {
				f.Value = &v
			} else if sensitiveField(n) {
				f.ValueOmitted = true
			}
		}
		i := formOf(n, frame)
		out[i].Fields = append(out[i].Fields, f)
	})
	return out, truncated
}

func optionsOf(sel *node) []Option {
	var out []Option
	var walk func(*node)
	walk = func(n *node) {
		for _, c := range n.Children {
			if c.Type != 1 {
				continue
			}
			if c.Tag == "option" {
				t := textExcept(c, nil)
				v, ok := c.attr("value")
				if !ok {
					v = t
				}
				out = append(out, Option{Value: v, Text: t, Selected: c.Selected})
				if len(out) >= 500 {
					return
				}
				continue
			}
			walk(c)
		}
	}
	walk(sel)
	return out
}

type DomNode struct {
	Tag      string            `json:"tag,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Text     string            `json:"text,omitempty"`
	Value    *string           `json:"value,omitempty"`
	Checked  bool              `json:"checked,omitempty"`
	Box      []int             `json:"box,omitempty"`
	Hidden   bool              `json:"hidden,omitempty"`
	Frame    string            `json:"frame,omitempty"`
	Children []*DomNode        `json:"children,omitempty"`
}

func domTree(d *document, maxNodes int, hidden bool) (*DomNode, int, bool) {
	count := 0
	truncated := false
	var conv func(*node) []*DomNode
	conv = func(n *node) []*DomNode {
		if truncated {
			return nil
		}
		switch n.Type {
		case 3:
			if !hidden && !(n.Laid && n.Shown) {
				return nil
			}
			t := collapseSpace(n.Text)
			if strings.TrimSpace(t) == "" {
				return nil
			}
			count++
			if count > maxNodes {
				truncated = true
				return nil
			}
			return []*DomNode{{Text: t}}
		case 9, 11:
			var out []*DomNode
			for _, c := range n.Children {
				out = append(out, conv(c)...)
			}
			return out
		case 1:
		default:
			return nil
		}
		if n.Tag == "script" || n.Tag == "style" || n.Tag == "noscript" || n.Tag == "template" || n.Tag == "head" || n.Tag == "link" || n.Tag == "meta" {
			return nil
		}
		vis := n.visible()
		if !vis && !hidden {
			return nil
		}
		count++
		if count > maxNodes {
			truncated = true
			return nil
		}
		dn := &DomNode{Tag: n.Tag, Hidden: !vis}
		for _, a := range n.Attrs {
			k, v := a[0], a[1]
			if !keepAttrs[k] && k != "id" {
				continue
			}
			if k == "value" && (n.Tag == "input" || n.Tag == "textarea") {
				continue
			}
			if urlAttrs[k] {
				v = cleanURL(n.Doc.resolve(v))
			}
			if dn.Attrs == nil {
				dn.Attrs = map[string]string{}
			}
			dn.Attrs[k] = v
		}
		if n.Tag == "img" && n.Source != "" {
			if dn.Attrs == nil {
				dn.Attrs = map[string]string{}
			}
			dn.Attrs["src"] = cleanURL(n.Source)
		}
		if n.Tag == "input" || n.Tag == "textarea" || n.Tag == "select" {
			if v, ok := fieldValue(n); ok {
				dn.Value = &v
			}
			dn.Checked = n.Checked
		}
		if len(n.Box) == 4 {
			dn.Box = []int{int(math.Round(n.Box[0])), int(math.Round(n.Box[1])), int(math.Round(n.Box[2])), int(math.Round(n.Box[3]))}
		}
		for _, c := range n.Children {
			dn.Children = append(dn.Children, conv(c)...)
		}
		if n.Frame != nil {
			dn.Frame = n.Frame.URL
			dn.Children = append(dn.Children, conv(n.Frame.Root)...)
		}
		return []*DomNode{dn}
	}
	root := d.Root
	if b := element(d.Root, "body"); b != nil {
		root = b
	}
	nodes := conv(root)
	if len(nodes) == 0 {
		return &DomNode{Tag: "body"}, count, truncated
	}
	return nodes[0], count, truncated
}
