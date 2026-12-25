//go:build linux

package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/device/internal/peer"
	"golang.org/x/sys/unix"
)

const (
	socket = "@popcan.storage"
	system = 1000
)

func onFilesystem(dev string) func(path string) bool {
	if dev == "" {
		return nil
	}
	return func(path string) bool {
		var st unix.Statx_t
		err := unix.Statx(unix.AT_FDCWD, path, unix.AT_STATX_DONT_SYNC, unix.STATX_TYPE, &st)
		return err == nil && fmt.Sprintf("%d:%d", st.Dev_major, st.Dev_minor) == dev
	}
}

func holding(dir string, held func(string) bool, of func(uid int) bool) []holder {
	entries, _ := os.ReadDir("/proc")
	var out []holder
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		proc := filepath.Join("/proc", e.Name())
		var st unix.Stat_t
		if unix.Stat(proc, &st) != nil || !of(int(st.Uid)) || !uses(proc, dir, held) {
			continue
		}
		out = append(out, holder{pid, int(st.Uid)})
	}
	return out
}

func endHolder(dir string, held func(string) bool) func(holder) {
	return func(h holder) {
		fd, err := unix.PidfdOpen(h.pid, 0)
		if err != nil {
			return
		}
		defer unix.Close(fd)
		if !uses(filepath.Join("/proc", strconv.Itoa(h.pid)), dir, held) {
			return
		}
		log.Printf("ending process %d of %d, which uses %s", h.pid, h.uid, dir)
		if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil {
			log.Printf("end process %d: %v", h.pid, err)
		}
	}
}

func answer(c *net.UnixConn, uid uint32) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * releaseFor))
	if cred, ok := peer.Cred(c); !ok || cred.Uid != uid {
		return
	}
	line, err := bufio.NewReader(io.LimitReader(c, 32)).ReadString('\n')
	if err != nil {
		return
	}
	user, service, ok := parseRelease(line)
	if !ok {
		return
	}
	dir := fmt.Sprintf("/storage/emulated/%d", user)
	table, _ := os.ReadFile("/proc/self/mountinfo")
	held := onFilesystem(filesystem(parseMounts(string(table)), user))
	holders := func(dir string, of func(int) bool) []holder { return holding(dir, held, of) }
	if err := release(dir, service, holders, endHolder(dir, held), releaseFor); err != nil {
		log.Print(err)
		return
	}
	_, _ = io.WriteString(c, "free\n")
}

func serve(ln *net.UnixListener, uid uint32) error {
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return err
		}
		go answer(c, uid)
	}
}
