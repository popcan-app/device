//go:build linux

package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

func unbind(b staleBind) error {
	fd, err := unix.Open(atOwnerPath(b.user), unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	info, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", fd))
	if err != nil {
		return err
	}
	if id, ok := mountID(string(info)); !ok || id != b.id {
		return nil
	}
	return unix.Unmount(fmt.Sprintf("/proc/self/fd/%d", fd), unix.MNT_DETACH)
}

func repair(info string) error {
	stale, missing := plan(parseMounts(info))
	var errs []error
	for _, b := range stale {
		if err := unbind(b); err != nil {
			errs = append(errs, fmt.Errorf("remove the bind of profile %d: %w", b.user, err))
		}
	}
	for _, user := range missing {
		if err := unix.Mount(ownPath(user), atOwnerPath(user), "", unix.MS_BIND, ""); err != nil {
			errs = append(errs, fmt.Errorf("bind profile %d again: %w", user, err))
		}
	}
	return errors.Join(errs...)
}

func watch(table *os.File) error {
	for {
		if _, err := table.Seek(0, io.SeekStart); err != nil {
			return err
		}
		info, err := io.ReadAll(table)
		if err != nil {
			return err
		}
		if err := repair(string(info)); err != nil {
			log.Print(err)
		}
		for {
			_, err := unix.Poll([]unix.PollFd{{Fd: int32(table.Fd()), Events: unix.POLLPRI}}, -1)
			if err == nil {
				break
			}
			if !errors.Is(err, unix.EINTR) {
				return err
			}
		}
	}
}

func openTable() (*os.File, error) {
	const path = "/proc/self/mountinfo"
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("popcan-storage: ")
	table, err := openTable()
	if err != nil {
		log.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	go func() { log.Fatal(serve(ln, system)) }()
	go func() { log.Printf("saved files are not reported: %v", reportSaved()) }()
	log.Fatal(watch(table))
}
