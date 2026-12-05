package main

import (
	"strconv"
	"strings"
)

var blockTags = map[string]bool{
	"html": true, "body": true, "p": true, "div": true, "section": true, "article": true, "main": true, "header": true,
	"footer": true, "nav": true, "aside": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "table": true, "form": true, "fieldset": true,
	"figure": true, "figcaption": true, "dl": true, "dt": true, "dd": true, "hr": true, "address": true, "details": true,
	"summary": true, "menu": true, "legend": true, "caption": true,
}

type mdRenderer struct {
	plain bool
	main  bool
}

func (r *mdRenderer) render(d *document) string {
	root := d.Root
	if b := element(d.Root, "body"); b != nil {
		root = b
	}
	if r.main {
		if m := findMain(root); m != nil {
			root = m
		}
	}
	out := strings.Join(r.blocks(root.Children), "\n\n")
	if !r.plain && d.Title != "" && !strings.HasPrefix(out, "# ") && !strings.Contains(out, "\n# ") {
		out = "# " + r.escape(collapseSpace(d.Title)) + "\n\n" + out
	}
	return strings.TrimSpace(out) + "\n"
}

func findMain(n *node) *node {
	var main, article *node
	articles := 0
	var walk func(*node)
	walk = func(n *node) {
		if main != nil || (n.Type == 1 && !n.visible()) {
			return
		}
		if n.Type == 1 {
			if n.Tag == "main" || n.get("role") == "main" {
				main = n
				return
			}
			if n.Tag == "article" {
				articles++
				if article == nil {
					article = n
				}
				return
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(n)
	if main != nil {
		return main
	}
	if articles == 1 {
		return article
	}
	return nil
}

func (r *mdRenderer) skip(n *node) bool {
	if n.Type != 1 {
		return false
	}
	if dropTags[n.Tag] || !n.visible() {
		return true
	}
	if !r.main {
		return false
	}
	switch n.get("role") {
	case "navigation", "banner", "contentinfo", "complementary", "search":
		return true
	}
	switch n.Tag {
	case "nav", "aside":
		return true
	case "header", "footer":
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Tag == "article" || p.Tag == "main" {
				return false
			}
		}
		return true
	}
	return false
}

func isBlock(n *node) bool {
	if n.Type != 1 {
		return false
	}
	if blockTags[n.Tag] {
		return true
	}
	switch n.Display {
	case "", "contents", "none", "table-cell", "table-column", "table-column-group", "ruby", "ruby-text":
		return false
	}
	return !strings.HasPrefix(n.Display, "inline")
}

func (r *mdRenderer) flatten(children []*node, out []*node) []*node {
	for _, c := range children {
		if c.Type == 11 || (c.Type == 1 && c.Display == "contents" && !blockTags[c.Tag] && !r.skip(c)) {
			out = r.flatten(c.Children, out)
			continue
		}
		out = append(out, c)
	}
	return out
}

func (r *mdRenderer) blocks(children []*node) []string {
	var blocks []string
	var para strings.Builder
	flush := func() {
		if t := tidy(para.String()); t != "" {
			blocks = append(blocks, t)
		}
		para.Reset()
	}
	for _, c := range r.flatten(children, nil) {
		if r.skip(c) {
			continue
		}
		switch {
		case c.Type == 1 && c.Tag == "iframe":
			flush()
			if c.Frame != nil {
				if b := element(c.Frame.Root, "body"); b != nil {
					blocks = append(blocks, r.blocks(b.Children)...)
				}
			}
		case isBlock(c):
			flush()
			if b := r.block(c); b != "" {
				blocks = append(blocks, b)
			}
		default:
			para.WriteString(r.inline(c))
		}
	}
	flush()
	return blocks
}

func (r *mdRenderer) block(n *node) string {
	switch n.Tag {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		t := tidy(strings.ReplaceAll(r.inlineChildren(n), "\n", " "))
		if t == "" || r.plain {
			return t
		}
		return strings.Repeat("#", int(n.Tag[1]-'0')) + " " + t
	case "ul", "ol", "menu":
		return r.list(n)
	case "blockquote":
		t := strings.Join(r.blocks(n.Children), "\n\n")
		if r.plain || t == "" {
			return t
		}
		return prefixLines(t, "> ", "> ")
	case "pre":
		t := strings.Trim(rawText(n), "\n")
		if t == "" || r.plain {
			return t
		}
		fence := "```"
		for strings.Contains(t, fence) {
			fence += "`"
		}
		return fence + "\n" + t + "\n" + fence
	case "hr":
		if r.plain {
			return ""
		}
		return "---"
	case "table":
		return r.table(n)
	}
	return strings.Join(r.blocks(n.Children), "\n\n")
}

func (r *mdRenderer) list(n *node) string {
	ordered := n.Tag == "ol"
	num := 1
	if s, err := strconv.Atoi(n.get("start")); err == nil && ordered {
		num = s
	}
	var items []string
	for _, c := range r.flatten(n.Children, nil) {
		if r.skip(c) {
			continue
		}
		var body string
		if c.Type == 1 && c.Tag == "li" {
			body = strings.Join(r.blocks(c.Children), "\n")
		} else if isBlock(c) {
			body = r.block(c)
		} else {
			body = tidy(r.inline(c))
		}
		if body == "" {
			continue
		}
		marker := "- "
		if ordered {
			marker = strconv.Itoa(num) + ". "
			num++
		}
		items = append(items, prefixLines(body, marker, strings.Repeat(" ", len(marker))))
	}
	return strings.Join(items, "\n")
}

func (r *mdRenderer) table(n *node) string {
	var rows [][]string
	header := false
	var walk func(*node)
	walk = func(n *node) {
		for _, c := range n.Children {
			if c.Type != 1 || r.skip(c) {
				continue
			}
			if c.Tag == "tr" {
				var row []string
				for _, cell := range c.Children {
					if cell.Type == 1 && (cell.Tag == "td" || cell.Tag == "th") && !r.skip(cell) {
						if cell.Tag == "th" && len(rows) == 0 {
							header = true
						}
						t := tidy(strings.ReplaceAll(r.inlineChildren(cell), "\n", " "))
						row = append(row, strings.ReplaceAll(t, "|", `\|`))
					}
				}
				if len(row) > 0 {
					rows = append(rows, row)
				}
				continue
			}
			if c.Tag != "table" {
				walk(c)
			}
		}
	}
	walk(n)
	if len(rows) == 0 {
		return ""
	}
	if r.plain {
		lines := make([]string, len(rows))
		for i, row := range rows {
			lines[i] = strings.Join(row, "\t")
		}
		return strings.Join(lines, "\n")
	}
	cols := 0
	for _, row := range rows {
		cols = max(cols, len(row))
	}
	line := func(row []string) string {
		for len(row) < cols {
			row = append(row, "")
		}
		return "| " + strings.Join(row, " | ") + " |"
	}
	var b strings.Builder
	start := 0
	if header {
		b.WriteString(line(rows[0]))
		start = 1
	} else {
		b.WriteString(line(make([]string, cols)))
	}
	b.WriteString("\n|" + strings.Repeat(" --- |", cols))
	for _, row := range rows[start:] {
		b.WriteString("\n" + line(row))
	}
	return b.String()
}

func (r *mdRenderer) inlineChildren(n *node) string {
	var b strings.Builder
	for _, c := range n.Children {
		if !r.skip(c) {
			b.WriteString(r.inline(c))
		}
	}
	return b.String()
}

func (r *mdRenderer) inline(n *node) string {
	switch n.Type {
	case 3:
		if !n.Laid || !n.Shown {
			return ""
		}
		return r.escape(collapseSpace(n.Text))
	case 11:
		return r.inlineChildren(n)
	case 1:
	default:
		return ""
	}
	if r.skip(n) {
		return ""
	}
	switch n.Tag {
	case "br":
		return "\n"
	case "img":
		alt := r.escape(collapseSpace(n.get("alt")))
		src := n.Source
		if src == "" {
			src = n.Doc.resolve(n.get("src"))
		}
		src = cleanURL(src)
		if r.plain || src == "" || strings.HasPrefix(src, "data:") {
			return alt
		}
		return "![" + alt + "](" + mdURL(src) + ")"
	case "a":
		raw := r.inlineChildren(n)
		t := strings.TrimSpace(raw)
		lead, trail := "", ""
		if strings.HasPrefix(raw, " ") {
			lead = " "
		}
		if strings.HasSuffix(raw, " ") {
			trail = " "
		}
		if t == "" {
			t = r.escape(collapseSpace(firstNonEmpty(n.get("aria-label"), n.get("title"))))
		}
		href := ""
		if h, ok := n.attr("href"); ok {
			href = cleanURL(n.Doc.resolve(h))
		}
		if r.plain || href == "" || t == "" || strings.HasPrefix(href, "data:") {
			return lead + t + trail
		}
		return lead + "[" + strings.ReplaceAll(t, "\n", " ") + "](" + mdURL(href) + ")" + trail
	case "strong", "b":
		return r.wrap(r.inlineChildren(n), "**")
	case "em", "i":
		return r.wrap(r.inlineChildren(n), "*")
	case "del", "s", "strike":
		return r.wrap(r.inlineChildren(n), "~~")
	case "code", "kbd", "samp", "tt":
		t := collapseSpace(rawText(n))
		if r.plain || strings.TrimSpace(t) == "" {
			return t
		}
		return "`" + strings.ReplaceAll(strings.TrimSpace(t), "`", "'") + "`"
	case "iframe":
		if n.Frame != nil {
			if b := element(n.Frame.Root, "body"); b != nil {
				return " " + r.inlineChildren(b) + " "
			}
		}
		return ""
	case "input", "select", "textarea", "option", "button":
		if n.Tag == "button" {
			return " " + r.inlineChildren(n) + " "
		}
		return ""
	}
	t := r.inlineChildren(n)
	if isBlock(n) || n.Tag == "td" || n.Tag == "th" || n.Tag == "li" {
		return " " + t + " "
	}
	return t
}

func (r *mdRenderer) wrap(t, mark string) string {
	s := strings.TrimSpace(t)
	if s == "" || r.plain {
		return t
	}
	lead, trail := "", ""
	if strings.HasPrefix(t, " ") {
		lead = " "
	}
	if strings.HasSuffix(t, " ") {
		trail = " "
	}
	return lead + mark + s + mark + trail
}

func (r *mdRenderer) escape(s string) string {
	if r.plain {
		return s
	}
	return mdEscaper.Replace(s)
}

var mdEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", "&lt;", ">", "&gt;")

func mdURL(u string) string {
	return strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E").Replace(u)
}

func rawText(n *node) string {
	var b strings.Builder
	var walk func(*node)
	walk = func(n *node) {
		if n.Type == 3 {
			b.WriteString(n.Text)
			return
		}
		if n.Type == 1 && n.Tag == "br" {
			b.WriteByte('\n')
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func tidy(s string) string {
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func prefixLines(s, first, rest string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		switch {
		case i == 0:
			lines[i] = first + l
		case l == "":
		default:
			lines[i] = rest + l
		}
	}
	return strings.Join(lines, "\n")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
