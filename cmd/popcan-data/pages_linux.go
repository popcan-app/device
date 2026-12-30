package main

import (
	"io"
	"os"

	"golang.org/x/sys/unix"
)

const (
	pageWindow = 8 << 20
	largeFile  = 1 << 20
)

// onceReader keeps a file that is read once out of the phone's memory.
type onceReader struct {
	r         io.Reader
	fd        int
	keep      bool
	pos, done int64
}

func readOnce(f *os.File) *onceReader {
	fd := int(f.Fd())
	r := &onceReader{r: f, fd: fd}
	var s unix.Stat_t
	var c unix.Cachestat_t
	if unix.Fstat(fd, &s) == nil && unix.Cachestat(uint(fd), &unix.CachestatRange{}, &c, 0) == nil {
		r.keep = c.Cache > 0 && int64(c.Cache)*int64(os.Getpagesize())*2 >= s.Size
	}
	return r
}

func (r *onceReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.pos += int64(n)
	if !r.keep && r.pos-r.done >= pageWindow {
		_ = unix.Fadvise(r.fd, r.done, r.pos-r.done, unix.FADV_DONTNEED)
		r.done = r.pos
	}
	return n, err
}

func (r *onceReader) drop() {
	if !r.keep {
		_ = unix.Fadvise(r.fd, 0, 0, unix.FADV_DONTNEED)
	}
}

// dropWritten is for a file that is on the disk already; pages that are not stay. Small files stay too: an app reads them at its next start.
func dropWritten(fd int, size int64) {
	if size >= largeFile {
		_ = unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED)
	}
}
