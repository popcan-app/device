package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

func parseWeb(args []string) (string, map[string]any, error) {
	if len(args) == 0 {
		return "", nil, errors.New("web needs pages, html-clean, markdown, text, links or images")
	}
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	display := fs.Int("display", -1, "only pages on this display")
	maxBytes := fs.Int("max-bytes", 0, "maxBytes of the snapshot")
	main := fs.Bool("main", true, "markdown and text of the main content only")
	if err := fs.Parse(args[1:]); err != nil {
		return "", nil, err
	}
	params := map[string]any{}
	switch args[0] {
	case "pages":
		if *display >= 0 {
			params["display"] = *display
		}
		return "web.pages", params, nil
	case "html-clean", "markdown", "text", "links", "images":
		if fs.NArg() != 1 {
			return "", nil, errors.New("web " + args[0] + " needs a page from web pages")
		}
		params["page"], params["format"], params["main"] = fs.Arg(0), args[0], *main
		if *maxBytes > 0 {
			params["maxBytes"] = *maxBytes
		}
		return "web.snapshot", params, nil
	}
	return "", nil, fmt.Errorf("unknown web command %q", args[0])
}

func printWeb(method string, result json.RawMessage, out io.Writer) error {
	if method == "web.pages" {
		var r struct {
			Pages []struct {
				Page    string `json:"page"`
				Kind    string `json:"kind"`
				Package string `json:"package"`
				Display *int   `json:"display"`
				URL     string `json:"url"`
			} `json:"pages"`
		}
		if err := json.Unmarshal(result, &r); err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "DISPLAY\tKIND\tPACKAGE\tPAGE\tURL")
		for _, p := range r.Pages {
			d := "-"
			if p.Display != nil {
				d = fmt.Sprint(*p.Display)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", d, p.Kind, p.Package, p.Page, p.URL)
		}
		return w.Flush()
	}
	var r struct {
		Content *string `json:"content"`
	}
	if err := json.Unmarshal(result, &r); err != nil {
		return err
	}
	if r.Content != nil {
		_, err := io.WriteString(out, *r.Content)
		return err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, result, "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err := buf.WriteTo(out)
	return err
}

func webCall(send func(string, any) error, next func() (message, error), method string, params any, out io.Writer) error {
	var buf bytes.Buffer
	if err := call(send, next, method, params, &buf); err != nil {
		return err
	}
	return printWeb(method, bytes.TrimSpace(buf.Bytes()), out)
}
