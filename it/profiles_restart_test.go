//go:build it && linux

package it

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func storageLog(ctx context.Context, t *testing.T, since int64, user int, texts ...string) (n int) {
	t.Helper()
	log, err := dev.LogsRead(ctx, proto.LogFilter{Since: since, Max: 2000, Tags: []string{"ExternalStorageServiceImpl"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range log.Entries {
		for _, text := range texts {
			if strings.Contains(e.Message, fmt.Sprintf("%s with id: emulated;%d", text, user)) ||
				strings.Contains(e.Message, fmt.Sprintf("%s for id: emulated;%d", text, user)) {
				n++
			}
		}
	}
	return n
}

func TestProfileStorageStopsWithIt(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	since := time.Now().UnixMilli() - 1000
	user := cloneProfile(t, "it-again", true)
	for round := range 4 {
		eventually(t, 30*time.Second, "the profile's storage starts", func() bool {
			return storageLog(ctx, t, since, user, "Starting session") > round
		})
		if _, err := dev.ProfilesStop(ctx, proto.ProfileStop{User: user}); err != nil {
			t.Fatalf("profiles.stop: %v", err)
		}
		start := time.Now()
		if p, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{User: user}); err != nil || !p.Running {
			t.Fatalf("round %d: starting the profile again: %+v %v", round, p, err)
		}
		t.Logf("round %d: started again in %v", round, time.Since(start).Round(time.Millisecond))
		eventually(t, 30*time.Second, "the phone waits for the profile's old storage to end", func() bool {
			return storageLog(ctx, t, since, user, "Ending session", "Session already ended") > round
		})
	}
	if n := storageLog(ctx, t, since, user, "Session already started"); n > 0 {
		t.Errorf("the profile's storage started %d times over the one before it", n)
	}
	start := time.Now()
	cloneProfile(t, "it-after", true)
	t.Logf("another profile started in %v", time.Since(start).Round(time.Millisecond))
}
