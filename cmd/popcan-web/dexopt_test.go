package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakePM struct {
	mu        sync.Mutex
	calls     []string
	end       chan string
	deafUntil int
	cancels   int
}

func (f *fakePM) run(args ...string) ([]byte, error) {
	call := strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
	if call == "bg-dexopt-job --cancel" {
		f.mu.Lock()
		f.cancels++
		heard := f.cancels > f.deafUntil
		f.mu.Unlock()
		if heard {
			f.end <- "Job running...\nJob cancelled. See logs for details\n"
		}
		return []byte("Background dexopt job cancelled\n"), nil
	}
	out := <-f.end
	if out == "" {
		return nil, errors.New("exit status 255")
	}
	return []byte(out), nil
}

func (f *fakePM) jobs() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == "bg-dexopt-job" {
			n++
		}
	}
	return n
}

func dexoptCall(t *testing.T, o *ops, method string) dexoptState {
	t.Helper()
	res, err := o.call(context.Background(), method, nil)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return res.(dexoptState)
}

func TestDexoptRunsOneJobAndKeepsItsResult(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"Job running...\nJob finished. See logs for details\n", dexoptDone},
		{"Job running...\nJob encountered a fatal error\n", dexoptFailed},
		{"", dexoptFailed},
	} {
		f := &fakePM{end: make(chan string, 1)}
		o := &ops{dexopt: &dexopt{pm: f.run, wait: time.Millisecond}}
		if st := dexoptCall(t, o, "dexopt.state"); st != (dexoptState{}) {
			t.Fatalf("before any job: %+v", st)
		}
		first := dexoptCall(t, o, "dexopt.start")
		if again := dexoptCall(t, o, "dexopt.start"); !first.Running || first.StartedAt == 0 || again != first {
			t.Fatalf("start %+v, again %+v", first, again)
		}
		f.end <- c.out
		<-o.dexopt.ended
		st := dexoptCall(t, o, "dexopt.state")
		if st.Running || st.Result != c.want || st.EndedAt < st.StartedAt || f.jobs() != 1 {
			t.Fatalf("%q: %+v after %d jobs", c.out, st, f.jobs())
		}
	}
}

func TestDexoptCancelRepeatsUntilTheJobHearsIt(t *testing.T) {
	f := &fakePM{end: make(chan string, 8), deafUntil: 2}
	o := &ops{dexopt: &dexopt{pm: f.run, wait: 20 * time.Millisecond}}
	if st := dexoptCall(t, o, "dexopt.cancel"); st.Running || f.cancels != 0 {
		t.Fatalf("nothing to cancel: %+v, %d cancels", st, f.cancels)
	}
	dexoptCall(t, o, "dexopt.start")
	if st := dexoptCall(t, o, "dexopt.cancel"); st.Running || st.Result != dexoptCancelled || f.cancels < 3 {
		t.Fatalf("%+v after %d cancels", st, f.cancels)
	}
}

func TestDexoptCancelGivesUpInTime(t *testing.T) {
	f := &fakePM{end: make(chan string, 1), deafUntil: 100}
	o := &ops{dexopt: &dexopt{pm: f.run, wait: time.Millisecond}}
	dexoptCall(t, o, "dexopt.start")
	if st := dexoptCall(t, o, "dexopt.cancel"); !st.Running || f.cancels != cancelTries {
		t.Fatalf("%+v after %d cancels", st, f.cancels)
	}
	f.end <- "Job finished"
	<-o.dexopt.ended
}
