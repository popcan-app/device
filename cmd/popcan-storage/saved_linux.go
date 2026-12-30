//go:build linux

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/device/internal/peer"
	"golang.org/x/sys/unix"
)

const (
	media       = "/data/media"
	savedSocket = "@popcan.saved"
	packages    = "/data/system/packages.list"

	maxFolders = 20_000
	maxUnsent  = 5000
	maxBatch   = 250
	pairFor    = time.Second

	folderMask = unix.IN_CLOSE_WRITE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_CREATE | unix.IN_DELETE | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW
)

type change struct {
	wd     int32
	mask   uint32
	cookie uint32
	name   string
}

type away struct {
	path string
	dir  bool
	at   time.Time
}

type watcher struct {
	fd      int
	root    string
	folders map[int32]string
	away    map[uint32]away
	notes   *notes
	full    bool
	say     func(saved)
}

func newWatcher(root string, say func(saved)) (*watcher, *os.File, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, nil, os.NewSyscallError("inotify_init1", err)
	}
	w := &watcher{fd: fd, root: root, folders: map[int32]string{}, away: map[uint32]away{}, notes: newNotes(root, time.Now().Add(-time.Second), lookAt), say: say}
	w.add(root, false)
	return w, os.NewFile(uintptr(fd), "inotify"), nil
}

func lookAt(file string) (look, bool) {
	var st unix.Stat_t
	if unix.Lstat(file, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return look{}, false
	}
	return look{size: st.Size, mtime: time.Unix(st.Mtim.Unix()), ctime: time.Unix(st.Ctim.Unix())}, true
}

func (w *watcher) add(dir string, files bool) {
	if !watched(w.root, dir) {
		return
	}
	if len(w.folders) >= maxFolders {
		if !w.full {
			w.full = true
			log.Printf("more than %d folders on the shared storage; files in the others are not reported", maxFolders)
		}
		return
	}
	wd, err := unix.InotifyAddWatch(w.fd, dir, folderMask)
	if err != nil {
		if !errors.Is(err, unix.ENOENT) && !errors.Is(err, unix.ENOTDIR) {
			log.Printf("watch a folder of the shared storage: %v", err)
		}
		return
	}
	w.folders[int32(wd)] = dir
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir():
			w.add(p, files)
		case files && e.Type().IsRegular():
			w.notes.note(p, time.Now(), quiet)
		}
	}
}

func (w *watcher) leave(dir string) {
	for wd, p := range w.folders {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			_, _ = unix.InotifyRmWatch(w.fd, uint32(wd))
			delete(w.folders, wd)
		}
	}
}

func (w *watcher) movedDir(from, to string) {
	if !watched(w.root, to) || !watched(w.root, from) {
		w.leave(from)
		w.add(to, true)
		return
	}
	for wd, p := range w.folders {
		if p == from || strings.HasPrefix(p, from+"/") {
			w.folders[wd] = to + p[len(from):]
		}
	}
	w.notes.movedDir(from, to)
}

func (w *watcher) take(c change, now time.Time) {
	if c.mask&unix.IN_Q_OVERFLOW != 0 {
		log.Print("the kernel dropped changes of the shared storage; looking at every folder")
		since := w.notes.since
		w.notes.since = now.Add(-time.Minute)
		if w.notes.since.Before(since) {
			w.notes.since = since
		}
		w.add(w.root, true)
		return
	}
	dir, ok := w.folders[c.wd]
	if !ok {
		return
	}
	if c.mask&unix.IN_IGNORED != 0 {
		delete(w.folders, c.wd)
		return
	}
	if c.name == "" {
		return
	}
	p, isDir := filepath.Join(dir, c.name), c.mask&unix.IN_ISDIR != 0
	switch {
	case c.mask&unix.IN_MOVED_FROM != 0:
		w.away[c.cookie] = away{p, isDir, now}
	case c.mask&unix.IN_MOVED_TO != 0:
		from, paired := w.away[c.cookie]
		delete(w.away, c.cookie)
		switch {
		case isDir && paired:
			w.movedDir(from.path, p)
		case isDir:
			w.add(p, true)
		case paired:
			if s, ok := w.notes.moved(from.path, p, now); ok {
				w.say(s)
			}
		default:
			w.notes.note(p, now, published)
		}
	case c.mask&unix.IN_CREATE != 0:
		if isDir {
			w.add(p, true)
		}
	case c.mask&unix.IN_CLOSE_WRITE != 0:
		w.notes.note(p, now, quiet)
	case c.mask&unix.IN_DELETE != 0:
		w.notes.gone(p)
	}
}

func (w *watcher) settle(now time.Time) (wait time.Duration, more bool) {
	for cookie, a := range w.away {
		if now.Sub(a.at) < pairFor {
			continue
		}
		delete(w.away, cookie)
		if a.dir {
			w.leave(a.path)
		} else {
			w.notes.gone(a.path)
		}
	}
	for _, s := range w.notes.whole(now) {
		w.say(s)
	}
	next, more := w.notes.next()
	wait = max(next.Sub(now), 50*time.Millisecond)
	if len(w.away) > 0 {
		wait, more = min(max(wait, 0), pairFor), true
		if next.IsZero() {
			wait = pairFor
		}
	}
	return wait, more
}

func parseChanges(b []byte) []change {
	var out []change
	for len(b) >= unix.SizeofInotifyEvent {
		size := int(binary.NativeEndian.Uint32(b[12:]))
		if len(b) < unix.SizeofInotifyEvent+size {
			break
		}
		name, _, _ := bytes.Cut(b[unix.SizeofInotifyEvent:unix.SizeofInotifyEvent+size], []byte{0})
		out = append(out, change{int32(binary.NativeEndian.Uint32(b)), binary.NativeEndian.Uint32(b[4:]), binary.NativeEndian.Uint32(b[8:]), string(name)})
		b = b[unix.SizeofInotifyEvent+size:]
	}
	return out
}

func (w *watcher) run(f *os.File) error {
	changes := make(chan []change)
	failed := make(chan error, 1)
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := f.Read(buf)
			if err != nil {
				failed <- err
				return
			}
			changes <- parseChanges(buf[:n])
		}
	}()
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	for {
		select {
		case cs := <-changes:
			now := time.Now()
			for _, c := range cs {
				w.take(c, now)
			}
		case <-timer.C:
		case err := <-failed:
			return err
		}
		if wait, more := w.settle(time.Now()); more {
			timer.Reset(wait)
		} else {
			timer.Stop()
		}
	}
}

// outbox keeps what the system app has not taken yet, the newest maxUnsent.
type outbox struct {
	mu    sync.Mutex
	lines []saved
	wake  chan struct{}
}

func (o *outbox) add(s saved) {
	o.mu.Lock()
	o.lines = append(o.lines, s)
	o.lines = o.lines[max(0, len(o.lines)-maxUnsent):]
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) take() []saved {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := min(len(o.lines), maxBatch)
	out := o.lines[:n:n]
	o.lines = o.lines[n:]
	return out
}

func (o *outbox) back(s []saved) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lines = append(s, o.lines...)
	o.lines = o.lines[max(0, len(o.lines)-maxUnsent):]
}

// send tells one client until it goes; it answers each batch with a byte once it has it.
func (o *outbox) send(c net.Conn) {
	defer c.Close()
	gone := make(chan struct{})
	got := make(chan struct{})
	go func() {
		defer close(gone)
		b := make([]byte, 1)
		for {
			if _, err := c.Read(b); err != nil {
				return
			}
			got <- struct{}{}
		}
	}()
	defer func() {
		c.Close()
		for {
			select {
			case <-got:
			case <-gone:
				return
			}
		}
	}()
	for {
		batch := o.take()
		if len(batch) == 0 {
			select {
			case <-o.wake:
				continue
			case <-gone:
				return
			}
		}
		line, err := json.Marshal(batch)
		if err == nil {
			_, err = c.Write(append(line, '\n'))
		}
		if err != nil {
			o.back(batch)
			return
		}
		select {
		case <-got:
		case <-gone:
			o.back(batch)
			return
		}
	}
}

func reportSaved() error {
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: savedSocket, Net: "unix"})
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		if _, err := os.Stat(media); err == nil {
			break
		} else if i == 60 {
			return err
		}
		time.Sleep(time.Second)
	}
	out := &outbox{wake: make(chan struct{}, 1)}
	w, f, err := newWatcher(media, out.add)
	if err != nil {
		return err
	}
	go func() {
		for {
			c, err := ln.AcceptUnix()
			if err != nil {
				log.Print(err)
				return
			}
			if _, ok := peer.Admit(c, packages); !ok {
				c.Close()
				continue
			}
			out.send(c)
		}
	}()
	return w.run(f)
}
