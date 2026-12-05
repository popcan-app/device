package main

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"
)

func fakeDevice(t *testing.T, lines ...string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		in := bufio.NewReader(c)
		for _, l := range lines {
			if l == "<read>" {
				if _, err := in.ReadString('\n'); err != nil {
					return
				}
				continue
			}
			if _, err := c.Write([]byte(l + "\n")); err != nil {
				return
			}
		}
	}()
	return ln.Addr().String()
}

const hello = `{"event":"hello","data":{"protocol":"popcan.device","version":1,"features":[]}}`

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		lines   []string
		args    []string
		wantErr string
	}{
		{"call ok", []string{hello, "<read>", `{"event":"ime.editor","data":{}}`, `{"id":1,"ok":true,"result":{}}`}, []string{"call", "ime.commit", `{"text":"привет"}`}, ""},
		{"call fails", []string{hello, "<read>", `{"id":1,"ok":false,"error":{"code":"bad_params","message":"x"}}`}, []string{"call", "ime.commit"}, "call failed"},
		{"bad params", []string{hello}, []string{"call", "ime.commit", "{"}, "not valid JSON"},
		{"wait", []string{hello, `{"event":"other"}`, `{"event":"biometric.prompt","data":{}}`}, []string{"wait", "biometric.prompt"}, ""},
		{"no hello", []string{`{"id":1}`}, []string{"wait", "x"}, "hello"},
		{"garbage", []string{"not json"}, []string{"wait", "x"}, "hello"},
		{"closed", []string{hello}, []string{"wait", "x"}, "connection closed"},
		{"unknown", []string{hello}, []string{"dance"}, "unknown command"},
		{"no command", nil, nil, "no command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := "127.0.0.1:1"
			if tt.lines != nil {
				addr = fakeDevice(t, tt.lines...)
			}
			err := run(addr, 2*time.Second, tt.args)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
