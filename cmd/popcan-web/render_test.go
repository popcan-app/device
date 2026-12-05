package main

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func fakeSnapshot(t *testing.T, base, title, src string) []byte {
	t.Helper()
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	strs := []string{}
	idx := map[string]int{}
	s := func(v string) int {
		if i, ok := idx[v]; ok {
			return i
		}
		strs = append(strs, v)
		idx[v] = len(strs) - 1
		return idx[v]
	}
	type layout struct {
		node    int
		display string
		vis     string
	}
	var parents, types, names, values []int
	var attrs [][]int
	var lays []layout
	inputIdx, inputVal, checked := []int{}, []int{}, []int{}
	var walk func(n *html.Node, parent int, hidden bool, vis string)
	walk = func(n *html.Node, parent int, hidden bool, vis string) {
		i := len(parents)
		parents = append(parents, parent)
		var a []int
		switch n.Type {
		case html.DocumentNode:
			types, names, values = append(types, 9), append(names, s("#document")), append(values, -1)
		case html.ElementNode:
			types, names, values = append(types, 1), append(names, s(strings.ToUpper(n.Data))), append(values, -1)
			style := ""
			for _, at := range n.Attr {
				a = append(a, s(at.Key), s(at.Val))
				if at.Key == "style" {
					style = strings.ReplaceAll(at.Val, " ", "")
				}
				if at.Key == "hidden" {
					hidden = true
				}
				if at.Key == "value" && (n.Data == "input" || n.Data == "textarea") {
					inputIdx, inputVal = append(inputIdx, i), append(inputVal, s(at.Val))
				}
				if at.Key == "checked" {
					checked = append(checked, i)
				}
			}
			switch n.Data {
			case "head", "script", "style", "title", "meta", "link", "noscript", "template", "option":
				hidden = true
			}
			if strings.Contains(style, "display:none") {
				hidden = true
			}
			if strings.Contains(style, "visibility:hidden") {
				vis = "hidden"
			}
			display := "inline"
			if blockTags[n.Data] {
				display = "block"
			}
			if strings.Contains(style, "display:contents") {
				display = "contents"
			}
			if !hidden && display != "contents" {
				lays = append(lays, layout{i, display, vis})
			}
		case html.TextNode:
			types, names, values = append(types, 3), append(names, s("#text")), append(values, s(n.Data))
			if !hidden {
				lays = append(lays, layout{i, "inline", vis})
			}
		case html.CommentNode:
			types, names, values = append(types, 8), append(names, s("#comment")), append(values, s(n.Data))
		default:
			types, names, values = append(types, 10), append(names, s("html")), append(values, -1)
		}
		attrs = append(attrs, a)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, i, hidden, vis)
		}
	}
	walk(root, -1, false, "visible")
	nodeIndex := []int{}
	styles := [][]int{}
	bounds := [][]float64{}
	for _, l := range lays {
		nodeIndex = append(nodeIndex, l.node)
		styles = append(styles, []int{s(l.display), s(l.vis)})
		bounds = append(bounds, []float64{0, 0, 100, 20})
	}
	doc := map[string]any{
		"documentURL": s(base), "title": s(title), "baseURL": s(base), "contentLanguage": s(""),
		"nodes": map[string]any{
			"parentIndex": parents, "nodeType": types, "nodeName": names, "nodeValue": values, "attributes": attrs,
			"inputValue": map[string]any{"index": inputIdx, "value": inputVal}, "inputChecked": map[string]any{"index": checked},
		},
		"layout": map[string]any{"nodeIndex": nodeIndex, "styles": styles, "bounds": bounds},
	}
	b, err := json.Marshal(map[string]any{"documents": []any{doc}, "strings": strs})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const testPage = `<!doctype html><html lang="en"><head><title>Shop</title><script>track()</script><style>p{}</style></head>
<body onload="x()">
<nav><a href="/">Home</a> <a href="/about">About</a></nav>
<main>
<h1 class="hero" style="color:red">Fresh   <em>cans</em></h1>
<!-- a comment -->
<p>Read the <a href="docs/guide.html?utm_source=x&amp;id=7" onclick="t()" data-track="1">guide</a> and <strong>buy</strong> now.</p>
<p hidden>secret hidden</p>
<p style="display:none">gone</p>
<p style="visibility:hidden">invisible</p>
<img src="/img/can.png" alt="A can" data-src="x">
<ul><li>One</li><li>Two <a href="https://example.org/x">ext</a></li></ul>
<table><tr><th>Name</th><th>Price</th></tr><tr><td>Cola</td><td>1|2</td></tr></table>
<pre>line 1
  line 2</pre>
<div style="display:contents"><p>contents child</p></div>
<form action="/login" method="post">
<label for="u">User</label><input id="u" name="user" value="ada" required>
<label>Password <input type="password" name="pw" value="hunter2"></label>
<input type="hidden" name="csrf" value="tok">
<input type="checkbox" name="keep" checked aria-label="Keep me">
<select name="lang"><option value="en" selected>English</option><option value="ru">Русский</option></select>
<textarea name="note">Ring twice</textarea>
<button type="submit">Sign in</button>
</form>
</main>
<footer>Copyright</footer>
<input name="q" placeholder="Search">
</body></html>`

func testDoc(t *testing.T) *document {
	t.Helper()
	docs, err := parseSnapshot(fakeSnapshot(t, "https://shop.example/a/b.html", "Shop", testPage))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range docs[0].Root.Children {
		_ = n
	}
	markSelected(docs[0].Root)
	return docs[0]
}

func markSelected(n *node) {
	if n.Type == 1 && n.Tag == "option" && n.has("selected") {
		n.Selected = true
	}
	for _, c := range n.Children {
		markSelected(c)
	}
}

func TestMarkdown(t *testing.T) {
	d := testDoc(t)
	md := (&mdRenderer{main: true}).render(d)
	for _, want := range []string{
		"# Fresh *cans*",
		"Read the [guide](https://shop.example/a/docs/guide.html?id=7) and **buy** now.",
		"![A can](https://shop.example/img/can.png)",
		"- One\n- Two [ext](https://example.org/x)",
		"| Name | Price |\n| --- | --- |\n| Cola | 1\\|2 |",
		"```\nline 1\n  line 2\n```",
		"contents child",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	for _, bad := range []string{"secret hidden", "gone", "invisible", "Home", "Copyright", "track()", "a comment", "utm_source"} {
		if strings.Contains(md, bad) {
			t.Errorf("markdown has %q:\n%s", bad, md)
		}
	}
	all := (&mdRenderer{}).render(d)
	if !strings.Contains(all, "[About](https://shop.example/about)") || !strings.Contains(all, "Copyright") {
		t.Errorf("main:false lost navigation or footer:\n%s", all)
	}
	text := (&mdRenderer{plain: true, main: true}).render(d)
	if strings.Contains(text, "**") || strings.Contains(text, "](") || !strings.Contains(text, "Read the guide and buy now.") {
		t.Errorf("text has markup or lost text:\n%s", text)
	}
}

func TestCleanHTML(t *testing.T) {
	out := string(cleanHTML(testDoc(t)))
	for _, want := range []string{
		`<title>Shop</title>`, `<html lang="en">`,
		`<a href="https://shop.example/a/docs/guide.html?id=7">guide</a>`,
		`<img src="https://shop.example/img/can.png" alt="A can"/>`,
		`<input id="u" name="user" required="" value="ada"/>`,
		`<form action="https://shop.example/login" method="post">`,
		`<textarea name="note">Ring twice</textarea>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("clean html lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"<script", "<style", "onclick", "onload", "data-track", "class=", "style=", "a comment",
		"secret hidden", "gone", "invisible", "hunter2", "csrf", "data-src"} {
		if strings.Contains(out, bad) {
			t.Errorf("clean html has %q:\n%s", bad, out)
		}
	}
}

func TestLinksImages(t *testing.T) {
	d := testDoc(t)
	l, tr := links(d, 100)
	if tr || len(l) != 4 {
		t.Fatalf("links = %+v (truncated %t)", l, tr)
	}
	if l[2].URL != "https://shop.example/a/docs/guide.html?id=7" || l[2].Text != "guide" || !l[2].Visible {
		t.Errorf("guide link = %+v", l[2])
	}
	if l[0].URL != "https://shop.example/" || l[0].Text != "Home" {
		t.Errorf("home link = %+v", l[0])
	}
	if _, tr := links(d, 2); !tr {
		t.Error("links over max not truncated")
	}
	im, _ := images(d, 10)
	if len(im) != 1 || im[0].URL != "https://shop.example/img/can.png" || im[0].Alt != "A can" || im[0].Width != 100 {
		t.Errorf("images = %+v", im)
	}
}

func TestForms(t *testing.T) {
	f, tr := forms(testDoc(t), 100)
	if tr || len(f) != 2 {
		t.Fatalf("forms = %+v", f)
	}
	login := f[0]
	if login.Action != "https://shop.example/login" || login.Method != "post" || len(login.Fields) != 7 {
		t.Fatalf("login form = %+v", login)
	}
	byName := map[string]Field{}
	for _, x := range login.Fields {
		byName[x.Name] = x
	}
	if u := byName["user"]; u.Label != "User" || u.Value == nil || *u.Value != "ada" || !u.Required || u.Type != "text" {
		t.Errorf("user = %+v", u)
	}
	if pw := byName["pw"]; pw.Value != nil || !pw.ValueOmitted || pw.Label != "Password" {
		t.Errorf("pw = %+v", pw)
	}
	if k := byName["keep"]; k.Checked == nil || !*k.Checked || k.Label != "Keep me" {
		t.Errorf("keep = %+v", k)
	}
	if n := byName["note"]; n.Value == nil || *n.Value != "Ring twice" {
		t.Errorf("note = %+v", n)
	}
	if l := byName["lang"]; len(l.Options) != 2 || l.Value == nil || *l.Value != "en" {
		t.Errorf("lang = %+v", l)
	}
	if b := login.Fields[6]; b.Tag != "button" || b.Label != "Sign in" {
		t.Errorf("button = %+v", b)
	}
	if !f[1].Standalone || len(f[1].Fields) != 1 || f[1].Fields[0].Placeholder != "Search" {
		t.Errorf("standalone = %+v", f[1])
	}
}

func TestDomTree(t *testing.T) {
	tree, n, tr := domTree(testDoc(t), 5000, false)
	b, _ := json.Marshal(tree)
	s := string(b)
	if tr || n == 0 || tree.Tag != "body" || strings.Contains(s, "secret hidden") || strings.Contains(s, "hunter2") || !strings.Contains(s, `"tag":"h1"`) {
		t.Errorf("dom tree (%d, %t): %s", n, tr, s)
	}
	if _, _, tr := domTree(testDoc(t), 5, false); !tr {
		t.Error("dom over maxNodes not truncated")
	}
}

func TestCleanURL(t *testing.T) {
	tests := map[string]string{
		"https://a.example/x?utm_campaign=1&b=2&fbclid=3":   "https://a.example/x?b=2",
		"javascript:alert(1)":                               "",
		"https://a.example/x?q=1":                           "https://a.example/x?q=1",
		"data:image/png;base64," + strings.Repeat("A", 200): "data:image/png;base64,",
	}
	for in, want := range tests {
		if got := cleanURL(in); got != want {
			t.Errorf("cleanURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSnapshotRejectsGarbage(t *testing.T) {
	for _, in := range []string{`{}`, `{"documents":[{"nodes":{"parentIndex":[0],"nodeType":[]}}]}`, `not json`, `{"documents":[{}]}`} {
		if docs, err := parseSnapshot([]byte(in)); err == nil && len(docs) > 0 {
			t.Errorf("parseSnapshot(%s) accepted", in)
		}
	}
}

func TestMarkdownLinkPunctuation(t *testing.T) {
	docs, err := parseSnapshot(fakeSnapshot(t, "https://a.example/", "T", `<html><body><p>With a <a href="x">deep link</a>. <a href="y"> spaced </a>end</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if md := (&mdRenderer{}).render(docs[0]); !strings.Contains(md, "With a [deep link](https://a.example/x). [spaced](https://a.example/y) end") {
		t.Errorf("markdown = %q", md)
	}
}
