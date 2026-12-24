package main

import (
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestAppFilesPipeRefused(t *testing.T) {
	l := testLayout(t)
	pkg := "com.example.app"
	pipe := l.root("data", pkg) + "/pipe"
	if err := unix.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	soon := func(what string, op func() *failure) {
		t.Helper()
		done := make(chan *failure, 1)
		go func() { done <- op() }()
		select {
		case f := <-done:
			if f == nil || f.Code != "rejected" {
				t.Errorf("%s: %v, want rejected", what, f)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s of a named pipe blocks", what)
		}
	}
	soon("read", func() *failure { return readAppFile(io.Discard, l, pkg, "data", "/pipe", 0, nil) })
	off := int64(0)
	for _, o := range []*int64{nil, &off} {
		soon("write", func() *failure {
			_, f := writeAppFile(strings.NewReader("x"), l, pkg, "data", "/pipe", 1, o, false, testOwner())
			return f
		})
	}
}
