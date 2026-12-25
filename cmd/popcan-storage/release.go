package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	firstApp   = 10000
	perUser    = 100000
	releaseFor = 5 * time.Second
	endAfter   = 300 * time.Millisecond
	lookEvery  = 20 * time.Millisecond
)

type holder struct {
	pid int
	uid int
}

func parseRelease(line string) (user, service int, ok bool) {
	f := strings.Fields(line)
	if len(f) != 2 {
		return 0, 0, false
	}
	user, err := strconv.Atoi(f[0])
	if err != nil || user < 1 || user >= 1<<31/perUser {
		return 0, 0, false
	}
	service, err = strconv.Atoi(f[1])
	return user, service, err == nil && service >= firstApp && service < 2*firstApp
}

func inside(path, dir string) bool {
	rest, ok := strings.CutPrefix(path, dir)
	return ok && (rest == "" || rest[0] == '/' || rest[0] == ' ')
}

func filesystem(mounts []mount, user int) string {
	for i := len(mounts) - 1; i >= 0; i-- {
		if mounts[i].path == fmt.Sprintf("%s/%d/emulated", users, user) {
			return mounts[i].dev
		}
	}
	return ""
}

func uses(proc, dir string, held func(path string) bool) bool {
	fds, _ := os.ReadDir(filepath.Join(proc, "fd"))
	for _, fd := range fds {
		path := filepath.Join(proc, "fd", fd.Name())
		to, err := os.Readlink(path)
		if err == nil && (inside(to, dir) || held != nil && strings.HasPrefix(to, "/") && held(path)) {
			return true
		}
	}
	maps, _ := os.ReadFile(filepath.Join(proc, "maps"))
	for line := range strings.Lines(string(maps)) {
		if at := strings.IndexByte(line, '/'); at >= 0 && inside(strings.TrimSuffix(line[at:], "\n"), dir) {
			return true
		}
	}
	return false
}

func ends(uid, service int) bool {
	return uid%perUser >= firstApp && uid != service
}

func release(dir string, service int, holders func(dir string, of func(uid int) bool) []holder, end func(holder), limit time.Duration) error {
	began := time.Now()
	for ended := false; ; time.Sleep(lookEvery) {
		if len(holders(dir, func(uid int) bool { return uid == service })) == 0 {
			return nil
		}
		took := time.Since(began)
		if took >= limit {
			return fmt.Errorf("the storage service still uses %s", dir)
		}
		if ended || took < min(endAfter, limit/2) {
			continue
		}
		ended = true
		for _, h := range holders(dir, func(uid int) bool { return ends(uid, service) }) {
			end(h)
		}
	}
}
