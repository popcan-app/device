package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"testing"
)

func TestLogKeepsTheStartAndTheNewest(t *testing.T) {
	d, _ := newDaemon(t)
	read := func() []logLine {
		t.Helper()
		r := call(t, d, `{"id":1,"method":"log"}`)
		var got struct {
			Lines []logLine `json:"lines"`
		}
		if err := json.Unmarshal(r.Result.(json.RawMessage), &got); err != nil || !r.OK || got.Lines == nil {
			t.Fatalf("log: %+v, %v", r, err)
		}
		return got.Lines
	}
	if l := read(); len(l) != 0 {
		t.Fatalf("lines before the first: %+v", l)
	}
	logger := log.New(&d.log, "popcan-net: ", 0)
	logger.Print("available: led=true")
	for i := range 1000 {
		logger.Printf("reconcile: %d", i)
	}
	logger.Print(strings.Repeat("\u00e9", maxKeptLine))
	l := read()
	if len(l) != firstLines+recentLines || l[0].Message != "available: led=true" || l[0].Time == 0 {
		t.Fatalf("%d lines from %+v", len(l), l[0])
	}
	for i := 1; i < firstLines; i++ {
		if want := fmt.Sprintf("reconcile: %d", i-1); l[i].Message != want {
			t.Errorf("line %d: %q, not %q", i, l[i].Message, want)
		}
	}
	if m := l[len(l)-2].Message; m != "reconcile: 999" {
		t.Errorf("the last but one: %q", m)
	}
	if m := l[len(l)-1].Message; len(m) != maxKeptLine {
		t.Errorf("a long line kept with %d bytes", len(m))
	}
}
