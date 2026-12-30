//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func watchFolder(t *testing.T) (string, chan saved) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "0", "Download"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := make(chan saved, 1000)
	w, f, err := newWatcher(root, func(s saved) { got <- s })
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = w.run(f); close(done) }()
	t.Cleanup(func() { f.Close(); <-done })
	return root, got
}

func write(t *testing.T, elem ...string) string {
	t.Helper()
	p := filepath.Join(elem...)
	if err := os.WriteFile(p, []byte("whole"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWatcher(t *testing.T) {
	t.Parallel()
	root, got := watchFolder(t)
	down := filepath.Join(root, "0", "Download")
	write(t, down, "path.txt")
	write(t, down, ".pending-1-hidden.txt")
	part := write(t, down, "big.zip.part")
	if err := os.Rename(part, filepath.Join(down, "big.zip")); err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(root, "12", "Pictures", "Album")
	if err := os.MkdirAll(album, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, album, "a.jpg")
	data := filepath.Join(root, "0", "Android", "data", "x")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, data, "own.txt")
	slow, err := os.Create(filepath.Join(down, "slow.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	if _, err := slow.WriteString("half"); err != nil {
		t.Fatal(err)
	}

	want := map[string]int{"/Download/path.txt": 0, "/Download/big.zip": 0, "/Pictures/Album/a.jpg": 12}
	for deadline := time.After(10 * time.Second); len(want) > 0; {
		select {
		case s := <-got:
			if user, ok := want[s.Path]; !ok || user != s.User || s.Size != 5 || s.MTime == 0 {
				t.Errorf("told %+v", s)
			}
			delete(want, s.Path)
		case <-deadline:
			t.Fatalf("not told: %v", want)
		}
	}
	if err := os.Rename(album, filepath.Join(root, "12", "Pictures", "Trip")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "12", "Pictures", "Trip", "b.jpg")
	if s := <-got; s.Path != "/Pictures/Trip/b.jpg" || s.User != 12 {
		t.Errorf("in a folder with a new name: %+v", s)
	}
	if err := os.Rename(filepath.Join(down, "path.txt"), filepath.Join(down, "named.txt")); err != nil {
		t.Fatal(err)
	}
	if s := <-got; s != (saved{Path: "/Download/named.txt", From: "/Download/path.txt"}) {
		t.Errorf("a new name: %+v", s)
	}
	slow.Close()
	if s := <-got; s.Path != "/Download/slow.txt" || s.Size != 4 {
		t.Errorf("a slow file: %+v", s)
	}
}

func TestWatcherTakesHundredsAtOnce(t *testing.T) {
	t.Parallel()
	root, got := watchFolder(t)
	const n = 700
	for i := range n {
		write(t, root, "0", "Download", strconv.Itoa(i)+".jpg")
	}
	told := map[string]bool{}
	for deadline := time.After(20 * time.Second); len(told) < n; {
		select {
		case s := <-got:
			told[s.Path] = true
		case <-deadline:
			t.Fatalf("%d of %d told", len(told), n)
		}
	}
}

func TestOutboxKeepsWhatNobodyTook(t *testing.T) {
	out := &outbox{wake: make(chan struct{}, 1)}
	read := func(ack bool) []saved {
		t.Helper()
		ours, theirs := net.Pipe()
		done := make(chan struct{})
		go func() { out.send(ours); close(done) }()
		line, err := bufio.NewReader(theirs).ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		if ack {
			if _, err := theirs.Write([]byte{1}); err != nil {
				t.Fatal(err)
			}
		}
		theirs.Close()
		<-done
		var s []saved
		if err := json.Unmarshal(line, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for i := range maxUnsent + 10 {
		out.add(saved{Path: strconv.Itoa(i)})
	}
	if s := read(false); len(s) != maxBatch || s[0].Path != "10" {
		t.Fatalf("%d, from %s", len(s), s[0].Path)
	}
	out.add(saved{Path: "last"})
	if s := read(true); len(s) != maxBatch || s[0].Path != "11" {
		t.Fatalf("after a break: %d, from %s", len(s), s[0].Path)
	}
	var left []saved
	for batch := out.take(); len(batch) > 0; batch = out.take() {
		left = append(left, batch...)
	}
	if len(left) != maxUnsent-maxBatch || left[len(left)-1].Path != "last" {
		t.Fatalf("%d left", len(left))
	}
}

func TestBatchOfTheLongestNamesFitsALine(t *testing.T) {
	const line = 24 << 20 // DataHelper.MAX_LINE of the system app
	long := strings.Repeat("<", unix.PathMax)
	b, err := json.Marshal(slices.Repeat([]saved{{User: 999, Path: long, From: long}}, maxBatch))
	if err != nil || len(b) >= line {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
}
