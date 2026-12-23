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
	jobLimit    = 2 * time.Hour
)

type dexoptState struct {
	Running   bool   `json:"running"`
	StartedAt int64  `json:"startedAt,omitempty"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	Result    string `json:"result,omitempty"`
}

type dexopt struct {
	pm    func(ctx context.Context, args ...string) ([]byte, error)
	wait  time.Duration
	limit time.Duration
	mu    sync.Mutex
	state dexoptState
	ended chan struct{}
}

func androidDexopt() *dexopt {
	return &dexopt{wait: cancelWait, limit: jobLimit, pm: func(ctx context.Context, args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "/system/bin/cmd", append([]string{"package"}, args...)...)
		c.WaitDelay = time.Second
		return c.CombinedOutput()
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
		result := d.run()
		d.mu.Lock()
		defer d.mu.Unlock()
		d.state.Running, d.state.EndedAt, d.state.Result = false, time.Now().UnixMilli(), result
	}()
	return d.state
}

func (d *dexopt) run() string {
	ctx, stop := context.WithTimeout(context.Background(), d.limit)
	defer stop()
	out, err := d.pm(ctx, "bg-dexopt-job")
	if ctx.Err() != nil {
		cctx, cstop := context.WithTimeout(context.Background(), cancelTries*d.wait)
		defer cstop()
		_, _ = d.pm(cctx, "bg-dexopt-job", "--cancel")
	}
	return dexoptResult(out, err)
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
	for range cancelTries {
		if _, err := d.pm(ctx, "bg-dexopt-job", "--cancel"); err != nil {
			return d.current(), &failure{"internal", "package manager: " + err.Error()}
		}
		if !running {
			break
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
