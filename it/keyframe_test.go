//go:build it && linux

package it

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestKeyframeOnAStillScreen(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 2*time.Minute)
	if _, err := dev.InputKey(ctx, proto.Key{Code: 3}); err != nil {
		t.Fatal(err)
	}
	st, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 720, MaxFps: 30, IFrameInterval: 3600})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	units := make(chan byte, 1024)
	go func() {
		defer close(units)
		var tail []byte
		chunk := make([]byte, 64<<10)
		for {
			n, err := st.Read(chunk)
			if err != nil {
				return
			}
			tail = append(tail, chunk[:n]...)
			for _, typ := range nalTypes(tail) {
				units <- typ
			}
			tail = slices.Clone(tail[max(0, len(tail)-3):])
		}
	}()
	wait := func(limit time.Duration) (seen map[byte]int) {
		seen = map[byte]int{}
		after := time.After(limit)
		for {
			select {
			case typ, ok := <-units:
				if !ok {
					t.Fatalf("the stream ended after %v", seen)
				}
				if seen[typ]++; typ == 5 {
					return seen
				}
			case <-after:
				return seen
			}
		}
	}
	if seen := wait(45 * time.Second); seen[5] == 0 {
		t.Fatalf("no first keyframe: %v", seen)
	}
	quiet := func() bool {
		for range 60 {
			if len(wait(2*time.Second)) == 0 {
				return true
			}
		}
		return false
	}
	if !quiet() {
		t.Fatal("the home screen never stopped drawing")
	}
	for i := range 3 {
		asked := time.Now()
		if err := st.Keyframe(); err != nil {
			t.Fatal(err)
		}
		seen := wait(10 * time.Second)
		took := time.Since(asked)
		t.Logf("keyframe %d on a still screen after %v: NAL units %v", i, took.Round(time.Millisecond), seen)
		if seen[5] == 0 {
			t.Fatalf("no keyframe on a still screen: %v", seen)
		}
		if took > 2*time.Second {
			t.Errorf("a keyframe on a still screen took %v", took)
		}
		if !quiet() {
			t.Fatal("the stream did not go quiet after the keyframe")
		}
	}
	list, err := dev.DisplayList(ctx)
	if err != nil || len(list.Displays) != 1 {
		t.Errorf("displays after the restarts: %+v %v", list, err)
	}
}
