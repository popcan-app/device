//go:build it && linux

package it

import (
	"fmt"
	"net/url"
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

// Android locks a stopped profile's storage a moment after the stop, usually within 200 ms. The starts are spread over that time.
func TestProfileStartsRightAfterItsStop(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli()
	user := cloneProfile(t, "it-quick", true)
	storageUp(t, since, user)
	begun := time.Now().UnixMilli()
	for round := range 8 {
		if _, err := dev.ProfilesStop(ctxFor(t, time.Minute), proto.ProfileStop{User: user}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(round) * 25 * time.Millisecond)
		startAgain(t, user)
	}
	t.Logf("locked again by Android: %t, unlocked again: %t",
		tagSays(t, begun, "ActivityManager", "got locked unexpectedly"), tagSays(t, begun, "Popcan", "unlocking it again"))
}

const mediaPkg = "com.android.providers.media.module"

func probeDoes(t *testing.T, what string, params url.Values) {
	t.Helper()
	since := time.Now().UnixMilli() - 1000
	id := probe(t, 0, params)
	prefix := "PROBE " + what + " " + id + " "
	said := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, time.Minute)
	if got := strings.TrimPrefix(said, prefix); got != "open" && got != "done" {
		t.Fatalf("the probe's %s: %s", what, got)
	}
}

func storageService(t *testing.T) int {
	t.Helper()
	owner := 0
	r, err := dev.AppsRunning(ctxFor(t, time.Minute), proto.AppsRunning{Package: mediaPkg, User: &owner})
	if err != nil || len(r.Processes) != 1 {
		t.Fatalf("the storage service: %+v %v", r, err)
	}
	return r.Processes[0].PID
}

func allFiles(t *testing.T) {
	t.Helper()
	yes, no := true, false
	if _, err := dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, AllFiles: &yes}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = dev.AppsAccessSet(ctxFor(t, time.Minute), proto.AppAccessSet{Package: probePkg, AllFiles: &no})
	})
}

func TestStorageServiceOutlivesAFileHeldInAProfile(t *testing.T) {
	phase(t, "")
	allFiles(t)
	since := time.Now().UnixMilli()
	user := cloneProfile(t, "it-held", true)
	storageUp(t, since, user)
	service := storageService(t)
	for range 2 {
		probeDoes(t, "hold", url.Values{"hold": {fmt.Sprintf("/storage/emulated/%d/Download/held.txt", user)}})
		stopStorage(t, user)
		if now := storageService(t); now != service {
			t.Fatalf("the storage service of the phone died with the profile's storage: %d is now %d", service, now)
		}
		storageUp(t, startAgain(t, user), user)
	}
}

func TestStorageServiceOutlivesAScanOfAProfile(t *testing.T) {
	phase(t, "")
	allFiles(t)
	since := time.Now().UnixMilli()
	user := cloneProfile(t, "it-scanned", true)
	storageUp(t, since, user)
	service := storageService(t)
	probeDoes(t, "fill", url.Values{"fill": {fmt.Sprintf("/storage/emulated/%d/Download/many", user)}, "count": {"600"}})
	stopStorage(t, user)
	for round := range 16 {
		startAgain(t, user)
		time.Sleep(time.Duration(round) * 10 * time.Millisecond)
		stopStorage(t, user)
		if now := storageService(t); now != service {
			t.Fatalf("round %d: the storage service of the phone died with the profile's storage: %d is now %d", round, service, now)
		}
	}
}

// Android can't mark files for quotas on this file system and says so for each file it opened to try.
func workAfterUnmount(t *testing.T, since int64, user int) (late int) {
	t.Helper()
	log, err := dev.LogsRead(ctxFor(t, 30*time.Second), proto.LogFilter{Since: since, Max: 5000, Tags: []string{"vold", "StorageManager"}})
	if err != nil {
		t.Fatal(err)
	}
	looks := false
	for _, e := range log.Entries {
		looks = looks || e.Message == fmt.Sprintf("Killing all processes referencing /storage/emulated/%d", user)
		if looks && strings.HasPrefix(e.Message, fmt.Sprintf("Failed to set extended attributes for /storage/emulated/%d/", user)) {
			late++
		}
	}
	if !looks {
		t.Fatalf("vold did not look for who uses the files of profile %d", user)
	}
	return late
}

// The first scan of so many new files gives the storage service work on each of them, which goes on after the scan.
func TestStorageServiceOutlivesWorkOnNewFilesOfAProfile(t *testing.T) {
	phase(t, "")
	allFiles(t)
	since := time.Now().UnixMilli()
	user := cloneProfile(t, "it-new-files", true)
	storageUp(t, since, user)
	service := storageService(t)
	probeDoes(t, "fill", url.Values{"fill": {fmt.Sprintf("/storage/emulated/%d/Download/new", user)}, "count": {"2000"}})
	stopStorage(t, user)
	for round := range 8 {
		startAgain(t, user)
		time.Sleep(100*time.Millisecond + time.Duration(round)*60*time.Millisecond)
		since := time.Now().UnixMilli()
		stopStorage(t, user)
		if late := workAfterUnmount(t, since, user); late > 0 {
			t.Errorf("round %d: the storage service still worked on %d files when vold looked for who uses them", round, late)
		}
		if now := storageService(t); now != service {
			t.Fatalf("round %d: the storage service of the phone died with the profile's storage: %d is now %d", round, service, now)
		}
	}
}

func TestProfileStorageComesUpWhileItsServiceStartsAnew(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli()
	user := cloneProfile(t, "it-anew", true)
	storageUp(t, since, user)
	for round := range 8 {
		stopStorage(t, user)
		since := time.Now().UnixMilli()
		if _, err := dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: mediaPkg}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(round) * 10 * time.Millisecond)
		p, err := dev.ProfilesEnsure(ctxFor(t, time.Minute), proto.ProfileEnsure{User: user})
		if err != nil || !p.Running || !p.Storage {
			t.Fatalf("round %d: %+v %v", round, p, err)
		}
		storageUp(t, since, user)
	}
}
