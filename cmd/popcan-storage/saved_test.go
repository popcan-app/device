package main

import (
	"reflect"
	"testing"
	"time"
)

type disk map[string]look

func (d disk) look(p string) (look, bool) { l, ok := d[p]; return l, ok }

func TestSplitUser(t *testing.T) {
	for p, want := range map[string]saved{
		"/m/0/Download/a.pdf": {User: 0, Path: "/Download/a.pdf"},
		"/m/10/a":             {User: 10, Path: "/a"},
	} {
		if user, rel, ok := splitUser("/m", p); !ok || user != want.User || rel != want.Path {
			t.Errorf("%s: %d %s %t", p, user, rel, ok)
		}
	}
	for _, p := range []string{"/m", "/m/obb/x", "/m/-1/x", "/m/010/x", "/media/0/x", "/m/0/a\xff"} {
		if _, _, ok := splitUser("/m", p); ok {
			t.Errorf("%q was taken", p)
		}
	}
}

func TestFinal(t *testing.T) {
	for p, want := range map[string]bool{
		"/m/0/a.pdf": true, "/m/0/Download/Bill 1.PDF": true, "/m/0/Android/media/com.x/Media/b.jpg": true,
		"/m/0": false, "/m/a.pdf": false, "/m/0/Download/.pending-17-a.pdf": false, "/m/0/Download/.trashed-1-a": false,
		"/m/0/.thumbnails/1.jpg": false, "/m/0/Download/a.pdf.crdownload": false, "/m/0/Download/A.PART": false,
		"/m/0/Android/data/com.x/files/a": false, "/m/0/android/OBB/com.x/a": false, "/m/0/Pictures/x/.nomedia": false,
	} {
		if got := final("/m", p); got != want {
			t.Errorf("%s: %t", p, got)
		}
	}
}

func TestNotes(t *testing.T) {
	start := time.Unix(1000, 0)
	at := func(s float64) time.Time { return start.Add(time.Duration(s * float64(time.Second))) }
	file := func(size int64, s float64) look { return look{size, at(s), at(s)} }
	d := disk{}
	n := newNotes("/m", start, d.look)
	expect := func(what string, s float64, want ...string) {
		t.Helper()
		var got []string
		for _, w := range n.whole(at(s)) {
			got = append(got, w.Path)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}
	const a = "/m/0/Download/a.pdf"

	d[a] = file(10, 1)
	n.note(a, at(1), quiet)
	expect("too early", 2)
	d[a] = file(20, 2.5)
	expect("still growing", 3.1)
	expect("whole", 5.2, "/Download/a.pdf")
	expect("once", 9)

	d[a] = file(30, 10)
	n.note(a, at(10), quiet)
	expect("written anew within the minute", 20)
	expect("written anew", 66, "/Download/a.pdf")

	const p = "/m/0/Download/b.pdf.part"
	d[p] = file(5, 70)
	n.note(p, at(70), quiet)
	expect("an unfinished name", 80)
	d["/m/0/Download/b.pdf"] = file(5, 81)
	if s, ok := n.moved(p, "/m/0/Download/b.pdf", at(81)); ok {
		t.Fatalf("a finished download was called a new name: %+v", s)
	}
	expect("its final name", 81.5, "/Download/b.pdf")

	s, ok := n.moved("/m/0/Download/b.pdf", "/m/0/Documents/c.pdf", at(90))
	if want := (saved{Path: "/Documents/c.pdf", From: "/Download/b.pdf"}); !ok || s != want {
		t.Fatalf("a new name: %+v %t", s, ok)
	}
	expect("a file moved", 100)

	const x = "/m/10/DCIM/x.jpg"
	d[x] = file(7, 110)
	n.note(x, at(110), quiet)
	delete(d, x)
	d["/m/10/Pictures/y.jpg"] = file(7, 110)
	if _, ok := n.moved(x, "/m/10/Pictures/y.jpg", at(111)); ok {
		t.Fatal("a file named before it was told")
	}
	expect("told under its last name", 113, "/Pictures/y.jpg")

	d["/m/10/DCIM/sub/z.jpg"] = file(7, 120)
	n.note("/m/10/DCIM/sub/z.jpg", at(120), quiet)
	d["/m/10/DCIM/new/z.jpg"] = d["/m/10/DCIM/sub/z.jpg"]
	n.movedDir("/m/10/DCIM/sub", "/m/10/DCIM/new")
	expect("in a folder that got another name", 123, "/DCIM/new/z.jpg")

	d["/m/0/old"] = look{9, at(-50), at(-50)}
	n.note("/m/0/old", at(130), quiet)
	d["/m/0/empty"] = file(0, 130)
	n.note("/m/0/empty", at(130), quiet)
	expect("opened without a change, and empty", 140)
	if _, more := n.next(); more || len(n.open) != 0 {
		t.Errorf("left: %v", n.open)
	}
	expect("nothing", 300)
	if len(n.said) != 0 {
		t.Errorf("kept: %v", n.said)
	}
}
