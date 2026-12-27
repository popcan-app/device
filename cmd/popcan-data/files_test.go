package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestAppFilesLifecycle(t *testing.T) {
	l := testLayout(t)
	pkg := "com.example.app"
	own := testOwner()

	mk, f := mkdirAppDir(l, pkg, "data", "/prefs/sub", own)
	if f != nil || !mk.Created || mk.Path != "/prefs/sub" {
		t.Fatalf("mkdir: %+v %v", mk, f)
	}
	mk2, f := mkdirAppDir(l, pkg, "data", "/prefs/sub", own)
	if f != nil || mk2.Created {
		t.Fatalf("mkdir existing: %+v %v", mk2, f)
	}

	w, f := writeAppFile(strings.NewReader("hello "), l, pkg, "data", "/prefs/sub/token.txt", 6, nil, true, own)
	if f != nil || w.Size != 6 || w.Total != 6 {
		t.Fatalf("write1: %+v %v", w, f)
	}
	off := int64(6)
	w, f = writeAppFile(strings.NewReader("world"), l, pkg, "data", "/prefs/sub/token.txt", 5, &off, true, own)
	if f != nil || w.Size != 5 || w.Total != 11 {
		t.Fatalf("write2 resume: %+v %v", w, f)
	}
	tooFar := int64(20)
	if _, f := writeAppFile(strings.NewReader("x"), l, pkg, "data", "/prefs/sub/token.txt", 1, &tooFar, true, own); f == nil || f.Code != "bad_params" {
		t.Fatalf("expected bad_params for past EOF, got %v", f)
	}

	st, f := statAppFile(l, pkg, "data", "/prefs/sub/token.txt")
	if f != nil || st.Type != "file" || st.Size != 11 {
		t.Fatalf("stat: %+v %v", st, f)
	}
	ls, f := listAppFiles(l, pkg, "data", "/prefs/sub", 0, 10)
	if f != nil || ls.Total != 1 || ls.Entries[0].Name != "token.txt" {
		t.Fatalf("list: %+v %v", ls, f)
	}

	us, f := appUsage(l, pkg, "data", "/")
	if f != nil || len(us.Entries) != 1 || us.Entries[0].Name != "prefs" || us.Entries[0].Size < 11 {
		t.Fatalf("usage: %+v %v", us, f)
	}
	if _, f := appUsage(l, pkg, "data", "/nothing"); f == nil || f.Code != "not_found" {
		t.Fatalf("usage of a missing folder: %v", f)
	}

	var buf bytes.Buffer
	sz := int64(5)
	if f := readAppFile(&buf, l, pkg, "data", "/prefs/sub/token.txt", 6, &sz); f != nil {
		t.Fatalf("readAppFile: %v", f)
	}
	line, body, ok := bytes.Cut(buf.Bytes(), []byte("\n"))
	if !ok {
		t.Fatalf("missing header newline: %q", buf.String())
	}
	var rh readHeader
	if err := json.Unmarshal(line, &rh); err != nil {
		t.Fatal(err)
	}
	if !rh.OK || rh.Size != 5 || rh.Total != 11 || rh.Offset != 6 || string(body) != "world" {
		t.Fatalf("read mismatch: hdr=%+v body=%q", rh, body)
	}

	mv, f := moveAppFile(l, pkg, "data", "/prefs/sub/token.txt", "/files/moved.txt", false, own)
	if f != nil || mv.From != "/prefs/sub/token.txt" || mv.To != "/files/moved.txt" {
		t.Fatalf("move: %+v %v", mv, f)
	}
	if _, f := deleteAppFile(l, pkg, "data", "/", true); f == nil || f.Code != "rejected" {
		t.Fatalf("expected root delete rejection, got %v", f)
	}
	write(t, l.root("data", pkg)+"/prefs/a", "x")
	if _, f := deleteAppFile(l, pkg, "data", "/prefs", false); f == nil || f.Code != "conflict" {
		t.Fatalf("expected conflict on non-empty dir, got %v", f)
	}
	del, f := deleteAppFile(l, pkg, "data", "/prefs", true)
	if f != nil || del.Deleted != 3 {
		t.Fatalf("delete recursive: %+v %v", del, f)
	}
}

func TestAppFilesSymlinkRefused(t *testing.T) {
	l := testLayout(t)
	pkg := "com.example.app"
	own := testOwner()
	outside := t.TempDir()
	write(t, outside+"/secret", "secret")
	if err := os.Symlink(outside, l.root("data", pkg)+"/escape"); err != nil {
		t.Fatal(err)
	}
	if _, f := listAppFiles(l, pkg, "data", "/escape", 0, 10); f == nil || f.Code != "rejected" {
		t.Fatalf("expected rejected on symlink dir list, got %v", f)
	}
	if f := readAppFile(&bytes.Buffer{}, l, pkg, "data", "/escape/secret", 0, nil); f == nil || f.Code != "rejected" {
		t.Fatalf("expected rejected on read through symlink, got %v", f)
	}
	if _, f := writeAppFile(strings.NewReader("x"), l, pkg, "data", "/escape/new", 1, nil, true, own); f == nil || f.Code != "rejected" {
		t.Fatalf("expected rejected on write through symlink, got %v", f)
	}
	if err := os.Symlink(outside+"/secret", l.root("data", pkg)+"/linkfile"); err != nil {
		t.Fatal(err)
	}
	if _, f := writeAppFile(strings.NewReader("x"), l, pkg, "data", "/linkfile", 1, nil, true, own); f == nil || f.Code != "rejected" {
		t.Fatalf("expected rejected on symlink target write, got %v", f)
	}
}
