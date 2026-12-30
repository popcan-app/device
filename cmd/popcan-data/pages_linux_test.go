package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const tmpfsMagic = 0x01021994

func pagesInMemory(t *testing.T, path string) (cached, total int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	var c unix.Cachestat_t
	if err := unix.Cachestat(uint(f.Fd()), &unix.CachestatRange{}, &c, 0); err != nil {
		t.Skipf("cachestat: %v", err)
	}
	page := os.Getpagesize()
	return int(c.Cache), (int(st.Size()) + page - 1) / page
}

func onDisk(t *testing.T, l layout) {
	t.Helper()
	var s unix.Statfs_t
	if err := unix.Statfs(l.Data, &s); err != nil {
		t.Fatal(err)
	}
	if s.Type == tmpfsMagic {
		t.Skip("the temporary directory is on tmpfs")
	}
}

func evict(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED); err != nil {
		t.Fatal(err)
	}
	if n, _ := pagesInMemory(t, path); n != 0 {
		t.Skipf("the file system keeps %d pages", n)
	}
}

func TestAnExportLeavesNoPagesInMemory(t *testing.T) {
	src, dst := testLayout(t), testLayout(t)
	onDisk(t, src)
	const pkg = "com.example.app"
	video, warm := src.root("data", pkg)+"/files/video", src.root("data", pkg)+"/files/warm"
	content := strings.Repeat("0123456789abcdef", (2*pageWindow+pageWindow/2)/16) + "tail"
	write(t, video, content)
	write(t, warm, content)
	write(t, src.root("data", pkg)+"/shared_prefs/a.xml", "<map/>")
	evict(t, video)

	var buf bytes.Buffer
	if _, err := exportTar(&buf, src, pkg, []string{"data"}, false, nil); err != nil {
		t.Fatal(err)
	}
	if n, all := pagesInMemory(t, video); n > all/100 {
		t.Errorf("an export left %d of %d pages", n, all)
	}
	if n, all := pagesInMemory(t, warm); n < all/2 {
		t.Errorf("an export dropped a file that was in use: %d of %d pages left", n, all)
	}

	if _, _, err := importTar(bytes.NewReader(buf.Bytes()), dst, pkg, []string{"data"}, testOwner()); err != nil {
		t.Fatal(err)
	}
	restored := dst.root("data", pkg) + "/files/video"
	if b, err := os.ReadFile(restored); err != nil || string(b) != content {
		t.Fatalf("the restored file differs: %v", err)
	}
}

func TestAppFilesLeaveNoPagesInMemory(t *testing.T) {
	l := testLayout(t)
	onDisk(t, l)
	const pkg = "com.example.app"
	path := filepath.Join(l.root("data", pkg), "big")
	content := strings.Repeat("0123456789abcdef", largeFile/8)
	if _, f := writeAppFile(strings.NewReader(content), l, pkg, "data", "/big", int64(len(content)), nil, true, testOwner()); f != nil {
		t.Fatal(f)
	}
	if n, all := pagesInMemory(t, path); n > all/100 {
		t.Errorf("a write left %d of %d pages", n, all)
	}
	if f := readAppFile(io.Discard, l, pkg, "data", "/big", 0, nil); f != nil {
		t.Fatal(f)
	}
	if n, all := pagesInMemory(t, path); n > all/100 {
		t.Errorf("a read left %d of %d pages", n, all)
	}
	if _, err := os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if n, _ := pagesInMemory(t, path); n == 0 {
		t.Fatal("reading the file left nothing in memory")
	}
	if f := forgetAppFile(l, pkg, "data", "/big"); f != nil {
		t.Fatal(f)
	}
	if n, all := pagesInMemory(t, path); n > all/100 {
		t.Errorf("forget left %d of %d pages", n, all)
	}
}
