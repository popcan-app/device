package main

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

const (
	runtimeMounts = `612 611 0:98 / /proc rw,nosuid,nodev,noexec,relatime - proc proc rw
613 612 0:98 /sys /proc/sys ro,nosuid,nodev,noexec,relatime - proc proc rw
614 612 0:98 /sysrq-trigger /proc/sysrq-trigger ro,nosuid,nodev,noexec,relatime - proc proc rw
615 611 0:99 / /dev rw,nosuid - tmpfs tmpfs rw,size=65536k,mode=755
`
	initMount = "700 612 0:120 / /proc rw,relatime - proc proc rw,gid=3009,hidepid=invisible\n"
)

type fakeNode struct {
	info  string
	at    time.Time
	polls int
	// onSleep runs at each pause of the guard.
	onSleep func(*fakeNode)
}

func (n *fakeNode) mountinfo() (string, error) { return n.info, nil }

func (n *fakeNode) clock() clock {
	return clock{now: func() time.Time { return n.at }, sleep: func(d time.Duration) {
		n.polls++
		n.at = n.at.Add(d)
		if n.onSleep != nil {
			n.onSleep(n)
		}
	}}
}

func TestGuardSeesInitThatMountsAtOnce(t *testing.T) {
	n := &fakeNode{info: runtimeMounts, at: time.Unix(0, 0)}
	err := awaitProcMount(n.mountinfo, func() error {
		n.info += initMount
		return nil
	}, n.clock())
	if err != nil || n.polls != 0 {
		t.Fatalf("init mounted /proc as soon as it could: %v after %d polls", err, n.polls)
	}
}

func TestGuardWaitsForInit(t *testing.T) {
	n := &fakeNode{info: runtimeMounts, at: time.Unix(0, 0), onSleep: func(n *fakeNode) {
		if n.polls == 5 {
			n.info += initMount
		}
	}}
	if err := awaitProcMount(n.mountinfo, func() error { return nil }, n.clock()); err != nil || n.polls != 5 {
		t.Fatalf("got %v after %d polls, want the mount after 5", err, n.polls)
	}
}

func TestGuardLooksOnceMoreAfterTheLimit(t *testing.T) {
	n := &fakeNode{info: runtimeMounts, at: time.Unix(0, 0), onSleep: func(n *fakeNode) {
		n.at = n.at.Add(2 * guardLimit)
		n.info += initMount
	}}
	if err := awaitProcMount(n.mountinfo, func() error { return nil }, n.clock()); err != nil {
		t.Fatalf("a container paused past the limit has its mount: %v", err)
	}

	n = &fakeNode{info: runtimeMounts, at: time.Unix(0, 0)}
	mountDuringCheck := func() time.Time {
		if n.polls > 0 {
			n.info = runtimeMounts + initMount
			return time.Unix(0, 0).Add(2 * guardLimit)
		}
		return n.at
	}
	c := n.clock()
	c.now = mountDuringCheck
	if err := awaitProcMount(n.mountinfo, func() error { return nil }, c); err != nil {
		t.Fatalf("the mount came while the time was read: %v", err)
	}
}

func TestGuardGivesUpWithoutInit(t *testing.T) {
	n := &fakeNode{info: runtimeMounts, at: time.Unix(0, 0)}
	if err := awaitProcMount(n.mountinfo, func() error { return nil }, n.clock()); !errors.Is(err, errNoProcMount) {
		t.Fatalf("got %v, want %v", err, errNoProcMount)
	}
	if waited := n.at.Sub(time.Unix(0, 0)); waited < guardLimit {
		t.Fatalf("gave up after %v", waited)
	}
}

func TestGuardFailures(t *testing.T) {
	broken := errors.New("broken")
	n := &fakeNode{info: runtimeMounts}
	if err := awaitProcMount(n.mountinfo, func() error { return broken }, n.clock()); !errors.Is(err, broken) {
		t.Errorf("a guard that can't say it is ready: %v", err)
	}
	called := false
	err := awaitProcMount(func() (string, error) { return "", broken }, func() error { called = true; return nil }, n.clock())
	if !errors.Is(err, broken) || called {
		t.Errorf("a guard without a first count: %v, ready %v", err, called)
	}
}

func TestReadySignal(t *testing.T) {
	r, w := io.Pipe()
	go func() { _ = signalReady(w) }()
	if err := awaitReady(r); err != nil {
		t.Errorf("a ready guard: %v", err)
	}
	if err := awaitReady(strings.NewReader("")); err == nil {
		t.Error("a guard that ended early let Android start")
	}
}

func TestProcMounts(t *testing.T) {
	if got := procMounts(runtimeMounts); got != 1 {
		t.Errorf("the runtime's mounts below /proc don't count: %d", got)
	}
	if got := procMounts(runtimeMounts + initMount); got != 2 {
		t.Errorf("init's mount counts: %d", got)
	}
}
