package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

type screenshotOptions struct {
	params map[string]any
	out    string
}

func parseScreenshot(args []string) (screenshotOptions, error) {
	fs := flag.NewFlagSet("screenshot", flag.ContinueOnError)
	display := fs.Int("display", 0, "display id")
	format := fs.String("format", "png", "png or jpeg")
	quality := fs.Int("quality", 0, "JPEG quality 1 to 100 (device default 80)")
	maxSide := fs.Int("max-side", 0, "scale the longer side down to this many pixels")
	if err := fs.Parse(args); err != nil {
		return screenshotOptions{}, err
	}
	if fs.NArg() != 1 {
		return screenshotOptions{}, errors.New("screenshot needs an output file")
	}
	if *format != "png" && *format != "jpeg" {
		return screenshotOptions{}, errors.New("-format is png or jpeg")
	}
	p := map[string]any{"id": *display, "format": *format}
	if *quality != 0 {
		p["quality"] = *quality
	}
	if *maxSide != 0 {
		p["maxSide"] = *maxSide
	}
	return screenshotOptions{params: p, out: fs.Arg(0)}, nil
}

func saveScreenshot(result json.RawMessage, format, out string, log io.Writer) error {
	var r map[string]any
	if err := json.Unmarshal(result, &r); err != nil {
		return err
	}
	s, ok := r[format].(string)
	if !ok {
		return fmt.Errorf("the reply has no %s", format)
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(log, "%s: %vx%v %s, %d bytes\n", out, r["width"], r["height"], format, len(b))
	return nil
}

func screenshot(send func(string, any) error, next func() (message, error), o screenshotOptions, log io.Writer) error {
	if err := send("display.screenshot", o.params); err != nil {
		return err
	}
	for {
		m, err := next()
		if err != nil {
			return err
		}
		if m.ID == nil {
			continue
		}
		if m.OK == nil || !*m.OK {
			if m.Error != nil {
				return fmt.Errorf("%s: %s", m.Error.Code, m.Error.Message)
			}
			return errors.New("screenshot failed")
		}
		return saveScreenshot(m.Result, o.params["format"].(string), o.out, log)
	}
}
