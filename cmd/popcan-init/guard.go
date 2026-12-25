package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	guardPoll  = 2 * time.Millisecond
	guardLimit = 2 * time.Minute
)

var errNoProcMount = errors.New("init did not mount /proc within 2 minutes")

type clock struct {
	now   func() time.Time
	sleep func(time.Duration)
}

// awaitProcMount returns once /proc has one more mount than before ready was
// called. Init starts only after ready, so its mount is never in the first count.
func awaitProcMount(mountinfo func() (string, error), ready func() error, c clock) error {
	info, err := mountinfo()
	if err != nil {
		return err
	}
	initial := procMounts(info)
	if err := ready(); err != nil {
		return err
	}
	deadline := c.now().Add(guardLimit)
	for {
		late := c.now().After(deadline)
		info, err := mountinfo()
		if err != nil {
			return err
		}
		if procMounts(info) > initial {
			return nil
		}
		if late {
			return errNoProcMount
		}
		c.sleep(guardPoll)
	}
}

func procMounts(mountinfo string) int {
	n := 0
	for line := range strings.SplitSeq(mountinfo, "\n") {
		if f := strings.Fields(line); len(f) > 4 && f[4] == "/proc" {
			n++
		}
	}
	return n
}

func signalReady(w io.WriteCloser) error {
	if _, err := w.Write([]byte{1}); err != nil {
		return fmt.Errorf("signal ready: %w", err)
	}
	return w.Close()
}

func awaitReady(r io.Reader) error {
	if _, err := io.ReadFull(r, make([]byte, 1)); err != nil {
		return fmt.Errorf("the guard ended before it was ready: %w", err)
	}
	return nil
}
