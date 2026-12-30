package main

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	quiet     = 2 * time.Second
	published = 300 * time.Millisecond
	rewritten = time.Minute
	maxNoted  = 100_000
)

var unfinished = []string{".part", ".partial", ".tmp", ".temp", ".crdownload", ".download", ".opdownload", ".!ut", ".aria2"}

// saved is a file that became whole, or with From one that got another name.
type saved struct {
	User  int    `json:"user"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Size  int64  `json:"size,omitempty"`
	MTime int64  `json:"mtime,omitempty"`
}

type look struct {
	size         int64
	mtime, ctime time.Time
}

type noted struct {
	due  time.Time
	seen look
}

// notes hold the files below root that were closed or named and may still change.
type notes struct {
	root  string
	since time.Time
	look  func(string) (look, bool)
	open  map[string]noted
	said  map[string]time.Time
}

func newNotes(root string, since time.Time, look func(string) (look, bool)) *notes {
	return &notes{root: root, since: since, look: look, open: map[string]noted{}, said: map[string]time.Time{}}
}

func splitUser(root, file string) (user int, rel string, ok bool) {
	rest, ok := strings.CutPrefix(file, root+"/")
	if !ok || !utf8.ValidString(rest) {
		return 0, "", false
	}
	first, rel, _ := strings.Cut(rest, "/")
	user, err := strconv.Atoi(first)
	if err != nil || user < 0 || strconv.Itoa(user) != first {
		return 0, "", false
	}
	return user, "/" + rel, true
}

// watched says whether files below dir are of interest: not those of hidden folders and of the apps' own ones.
func watched(root, dir string) bool {
	if dir == root {
		return true
	}
	_, rel, ok := splitUser(root, dir)
	if !ok || strings.Contains(rel, "/.") {
		return false
	}
	low := strings.ToLower(rel) + "/"
	return !strings.HasPrefix(low, "/android/data/") && !strings.HasPrefix(low, "/android/obb/")
}

func final(root, file string) bool {
	if path.Dir(file) == root || !watched(root, path.Dir(file)) {
		return false
	}
	name := strings.ToLower(path.Base(file))
	return !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, "~") &&
		!slices.ContainsFunc(unfinished, func(s string) bool { return strings.HasSuffix(name, s) })
}

func (n *notes) note(file string, now time.Time, wait time.Duration) {
	if !final(n.root, file) || len(n.open) >= maxNoted {
		return
	}
	l, ok := n.look(file)
	if !ok {
		return
	}
	due := now.Add(wait)
	if at, ok := n.said[file]; ok && due.Before(at.Add(rewritten)) {
		due = at.Add(rewritten)
	}
	n.open[file] = noted{due, l}
}

func (n *notes) gone(file string) { delete(n.open, file) }

// moved returns the change of name to report, if from was a file already told or known.
func (n *notes) moved(from, to string, now time.Time) (saved, bool) {
	was, open := n.open[from]
	delete(n.open, from)
	if open || !final(n.root, from) {
		if open && final(n.root, to) {
			n.open[to] = was
			return saved{}, false
		}
		n.note(to, now, published)
		return saved{}, false
	}
	user, rel, ok := splitUser(n.root, to)
	_, old, same := splitUser(n.root, from)
	if at, ok := n.said[from]; ok {
		n.said[to] = at
		delete(n.said, from)
	}
	return saved{User: user, Path: rel, From: old}, ok && same && final(n.root, to)
}

func (n *notes) movedDir(from, to string) {
	for f, was := range maps.Clone(n.open) {
		if rest, ok := strings.CutPrefix(f, from+"/"); ok {
			delete(n.open, f)
			if final(n.root, to+"/"+rest) {
				n.open[to+"/"+rest] = was
			}
		}
	}
}

// whole takes out the files nobody has changed since they were noted.
func (n *notes) whole(now time.Time) []saved {
	for f, at := range n.said {
		if now.Sub(at) >= rewritten {
			delete(n.said, f)
		}
	}
	var due []string
	for f, was := range n.open {
		if !was.due.After(now) {
			due = append(due, f)
		}
	}
	slices.SortFunc(due, func(a, b string) int {
		if c := n.open[a].due.Compare(n.open[b].due); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	var out []saved
	for _, f := range due {
		was := n.open[f]
		delete(n.open, f)
		l, ok := n.look(f)
		if !ok || l.ctime.Before(n.since) {
			continue
		}
		if l.size != was.seen.size || !l.mtime.Equal(was.seen.mtime) {
			n.open[f] = noted{now.Add(quiet), l}
			continue
		}
		if l.size == 0 {
			continue
		}
		user, rel, ok := splitUser(n.root, f)
		if !ok {
			continue
		}
		n.said[f] = now
		out = append(out, saved{User: user, Path: rel, Size: l.size, MTime: l.mtime.UnixMilli()})
	}
	return out
}

func (n *notes) next() (time.Time, bool) {
	var first time.Time
	for _, was := range n.open {
		if first.IsZero() || was.due.Before(first) {
			first = was.due
		}
	}
	return first, !first.IsZero()
}
