//go:build it && linux

package it

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func tagSays(t *testing.T, since int64, tag, text string) bool {
	t.Helper()
	log, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Since: since, Max: 5000, Tag: tag})
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(log.Entries, func(e proto.LogEntry) bool { return strings.Contains(e.Message, text) })
}

func storageUp(t *testing.T, since int64, user int) {
	t.Helper()
	eventually(t, 30*time.Second, fmt.Sprintf("profile %d has shared storage", user), func() bool {
		return tagSays(t, since, "vold", fmt.Sprintf("Bind mounted /mnt/user/0/emulated/0 on /mnt/user/%d/emulated/0", user))
	})
}

func stopStorage(t *testing.T, user int) {
	t.Helper()
	since := time.Now().UnixMilli()
	if _, err := dev.ProfilesStop(ctxFor(t, time.Minute), proto.ProfileStop{User: user}); err != nil {
		t.Fatalf("profiles.stop: %v", err)
	}
	eventually(t, 30*time.Second, fmt.Sprintf("the storage of profile %d is unmounted", user), func() bool {
		return tagSays(t, since, "vold", fmt.Sprintf("Unmounting pass_through_path /mnt/pass_through/%d/emulated", user))
	})
}

func startAgain(t *testing.T, user int) (since int64) {
	t.Helper()
	since = time.Now().UnixMilli()
	if p, err := dev.ProfilesEnsure(ctxFor(t, time.Minute), proto.ProfileEnsure{User: user}); err != nil || !p.Running {
		t.Fatalf("starting profile %d again: %+v %v", user, p, err)
	}
	return since
}

func TestProfileStorageComesUp(t *testing.T) {
	phase(t, "")
	for round := range 8 {
		since := time.Now().UnixMilli()
		user := cloneProfile(t, fmt.Sprintf("it-storage-%d", round), true)
		storageUp(t, since, user)
		for range 2 {
			stopStorage(t, user)
			storageUp(t, startAgain(t, user), user)
		}
		if _, err := dev.ProfilesRemove(ctxFor(t, time.Minute), proto.ProfileRef{User: user}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileStorageEndsBesideAnother(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli()
	first := cloneProfile(t, "it-beside-a", true)
	second := cloneProfile(t, "it-beside-b", true)
	storageUp(t, since, first)
	storageUp(t, since, second)
	for range 4 {
		stopped := time.Now().UnixMilli()
		stopStorage(t, first)
		storageUp(t, startAgain(t, first), first)
		if tagSays(t, stopped, "PopcanStorage", "did not end") {
			t.Errorf("the storage of profile %d was still held after its stop", first)
		}
	}
}
