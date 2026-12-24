package main

import (
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

func TestUntilTaken(t *testing.T) {
	for _, tt := range []struct {
		refusals, calls int
		with, want      error
	}{{0, 1, nil, nil}, {3, 4, unix.EAGAIN, nil}, {99, 10, unix.EAGAIN, unix.EAGAIN}, {99, 1, unix.EINVAL, unix.EINVAL}} {
		calls := 0
		fd, err := untilTaken(func() (int, error) {
			if calls++; calls <= tt.refusals {
				return -1, tt.with
			}
			return 7, nil
		})
		if calls != tt.calls || !errors.Is(err, tt.want) || (err == nil) != (fd == 7) {
			t.Errorf("%d refusals with %v: %d calls, %d, %v", tt.refusals, tt.with, calls, fd, err)
		}
	}
}
