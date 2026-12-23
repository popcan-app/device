package main

import (
	"bytes"
	"context"
	"os/exec"
	"sync"
	"time"
)

const (
	dexoptDone      = "done"
	dexoptCancelled = "cancelled"
	dexoptFailed    = "failed"

	cancelTries = 5
	cancelWait  = time.Second
)

type dexoptState struct {
	Running   bool   `json:"running"`
	StartedAt int64  `json:"startedAt,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	Result    string `json:"result,omitempty"`
}

type dexopt struct {
	pm    func(args ...string) ([]byte, error)
	wait  time.Duration
	mu    sync.Mutex
	state dexoptState
	ended chan struct{}
}

func androidDexopt() *dexopt {
	return &dexopt{wait: cancelWait, pm: func(args ...string) ([]byte, error) {
		return exec.Command("/system/bin/cmd", append([]string{"package"}, args...)...).CombinedOutput()
	}}
}

func dexoptResult(out []byte, err error) string {
	switch {
	case err != nil:
		return dexoptFailed
	case bytes.Contains(out, []byte("Job cancelled")):
		return dexoptCancelled
	case bytes.Contains(out, []byte("Job finished")):
		return dexoptDone
	}
	return dexoptFailed
}

func (d *dexopt) start() dexoptState {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state.Running {
		return d.state
	}
	d.state = dexoptState{Running: true, StartedAt: time.Now().UnixMilli()}
	ended := make(chan struct{})
	d.ended = ended
	go func() {
		defer close(ended)
		result := dexoptResult(d.pm("bg-dexopt-job"))
		d.mu.Lock()
		defer d.mu.Unlock()
		d.state.Running, d.state.EndedAt, d.state.Result = false, time.Now().UnixMilli(), result
	}()
	return d.state
}

func (d *dexopt) current() dexoptState {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.state
}

func (d *dexopt) cancel(ctx context.Context) (dexoptState, error) {
	d.mu.Lock()
	running, ended := d.state.Running, d.ended
	d.mu.Unlock()
	for try := 0; running && try < cancelTries; try++ {
		if _, err := d.pm("bg-dexopt-job", "--cancel"); err != nil {
			return d.current(), &failure{"internal", "package manager: " + err.Error()}
		}
		select {
		case <-ended:
			return d.current(), nil
		case <-ctx.Done():
			return d.current(), nil
		case <-time.After(d.wait):
		}
	}
	return d.current(), nil
}
