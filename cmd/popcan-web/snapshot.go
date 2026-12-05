package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

const maxNodes = 400000

type rareString struct {
	Index []int `json:"index"`
	Value []int `json:"value"`
}

type rareBool struct {
	Index []int `json:"index"`
}

type rareInt struct {
	Index []int `json:"index"`
	Value []int `json:"value"`
}

type rawSnapshot struct {
	Documents []struct {
		DocumentURL int `json:"documentURL"`
		Title       int `json:"title"`
		BaseURL     int `json:"baseURL"`
		Language    int `json:"contentLanguage"`
		Nodes       struct {
			ParentIndex     []int      `json:"parentIndex"`
			NodeType        []int      `json:"nodeType"`
			NodeName        []int      `json:"nodeName"`
			NodeValue       []int      `json:"nodeValue"`
			Attributes      [][]int    `json:"attributes"`
			InputValue      rareString `json:"inputValue"`
			InputChecked    rareBool   `json:"inputChecked"`
			OptionSelected  rareBool   `json:"optionSelected"`
			ContentDocument rareInt    `json:"contentDocumentIndex"`
			PseudoType      rareString `json:"pseudoType"`
			CurrentSource   rareString `json:"currentSourceURL"`
		} `json:"nodes"`
		Layout struct {
			NodeIndex []int       `json:"nodeIndex"`
			Styles    [][]int     `json:"styles"`
			Bounds    [][]float64 `json:"bounds"`
		} `json:"layout"`
	} `json:"documents"`
	Strings []string `json:"strings"`
}

var snapshotStyles = []string{"display", "visibility"}

type node struct {
	Type      int
	Tag       string
	Text      string
	Attrs     [][2]string
	Children  []*node
	Parent    *node
	Doc       *document
	Box       []float64
	Display   string
	Laid      bool
	Shown     bool
	Value     *string
	Checked   bool
	Selected  bool
	Source    string
	Frame     *document
	keep      bool
	keepKnown bool
}

type document struct {
	URL      string
	Title    string
	Base     *url.URL
	Language string
	Root     *node
}

func (n *node) attr(name string) (string, bool) {
	for _, a := range n.Attrs {
		if a[0] == name {
			return a[1], true
		}
	}
	return "", false
}

func (n *node) get(name string) string {
	v, _ := n.attr(name)
	return v
}

func (n *node) has(name string) bool {
	_, ok := n.attr(name)
	return ok
}

func (d *document) resolve(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if d.Base != nil {
		u = d.Base.ResolveReference(u)
	}
	return u.String()
}

func parseSnapshot(b []byte) ([]*document, error) {
	var raw rawSnapshot
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	str := func(i int) string {
		if i < 0 || i >= len(raw.Strings) {
			return ""
		}
		return raw.Strings[i]
	}
	docs := make([]*document, len(raw.Documents))
	total := 0
	for di, rd := range raw.Documents {
		d := &document{URL: str(rd.DocumentURL), Title: str(rd.Title), Language: str(rd.Language)}
		base := str(rd.BaseURL)
		if base == "" {
			base = d.URL
		}
		if u, err := url.Parse(base); err == nil {
			d.Base = u
		}
		docs[di] = d
		total += len(rd.Nodes.ParentIndex)
		if total > maxNodes {
			return nil, errors.New("the page has too many nodes")
		}
	}
	for di, rd := range raw.Documents {
		d := docs[di]
		rn := rd.Nodes
		n := len(rn.ParentIndex)
		if len(rn.NodeType) != n || len(rn.NodeName) != n {
			return nil, errors.New("malformed snapshot")
		}
		nodes := make([]*node, n)
		for i := range n {
			nd := &node{Type: rn.NodeType[i], Doc: d}
			name := str(rn.NodeName[i])
			if nd.Type == 1 {
				nd.Tag = strings.ToLower(name)
			} else {
				nd.Tag = name
			}
			if i < len(rn.NodeValue) {
				nd.Text = str(rn.NodeValue[i])
			}
			if i < len(rn.Attributes) {
				a := rn.Attributes[i]
				for j := 0; j+1 < len(a); j += 2 {
					nd.Attrs = append(nd.Attrs, [2]string{strings.ToLower(str(a[j])), str(a[j+1])})
				}
			}
			nodes[i] = nd
		}
		for k, i := range rn.InputValue.Index {
			if i >= 0 && i < n && k < len(rn.InputValue.Value) {
				v := str(rn.InputValue.Value[k])
				nodes[i].Value = &v
			}
		}
		for _, i := range rn.InputChecked.Index {
			if i >= 0 && i < n {
				nodes[i].Checked = true
			}
		}
		for _, i := range rn.OptionSelected.Index {
			if i >= 0 && i < n {
				nodes[i].Selected = true
			}
		}
		for k, i := range rn.CurrentSource.Index {
			if i >= 0 && i < n && k < len(rn.CurrentSource.Value) {
				nodes[i].Source = str(rn.CurrentSource.Value[k])
			}
		}
		pseudo := map[int]bool{}
		for _, i := range rn.PseudoType.Index {
			pseudo[i] = true
		}
		for k, i := range rn.ContentDocument.Index {
			if i >= 0 && i < n && k < len(rn.ContentDocument.Value) {
				if j := rn.ContentDocument.Value[k]; j >= 0 && j < len(docs) && j != di {
					nodes[i].Frame = docs[j]
				}
			}
		}
		lay := rd.Layout
		for k, i := range lay.NodeIndex {
			if i < 0 || i >= n {
				continue
			}
			nd := nodes[i]
			nd.Laid = true
			nd.Shown = true
			if k < len(lay.Styles) {
				s := lay.Styles[k]
				if len(s) > 0 {
					nd.Display = str(s[0])
				}
				if len(s) > 1 {
					if v := str(s[1]); v == "hidden" || v == "collapse" {
						nd.Shown = false
					}
				}
			}
			if k < len(lay.Bounds) && len(lay.Bounds[k]) == 4 {
				nd.Box = lay.Bounds[k]
			}
		}
		for i := range n {
			p := rn.ParentIndex[i]
			if p < 0 || p >= i || pseudo[i] {
				if p < 0 && d.Root == nil {
					d.Root = nodes[i]
				}
				continue
			}
			nodes[i].Parent = nodes[p]
			nodes[p].Children = append(nodes[p].Children, nodes[i])
		}
	}
	for _, d := range docs {
		if d.Root == nil {
			return nil, errors.New("malformed snapshot: a document without nodes")
		}
	}
	return docs, nil
}

func (n *node) visible() bool {
	if n.keepKnown {
		return n.keep
	}
	n.keepKnown = true
	v := n.Laid && n.Shown
	if n.Type == 1 && (n.has("hidden") || n.get("aria-hidden") == "true") {
		n.keep = false
		return false
	}
	for _, c := range n.Children {
		if c.visible() {
			v = true
		}
	}
	if n.Frame != nil && n.Frame.Root.visible() {
		v = true
	}
	n.keep = v
	return v
}

func element(n *node, tag string) *node {
	if n.Type == 1 && n.Tag == tag {
		return n
	}
	for _, c := range n.Children {
		if f := element(c, tag); f != nil {
			return f
		}
	}
	return nil
}
