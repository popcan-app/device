package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestParseRelease(t *testing.T) {
	if user, service, ok := parseRelease("18 10065\n"); !ok || user != 18 || service != 10065 {
		t.Fatalf("got %d %d %t", user, service, ok)
	}
	for _, line := range []string{"", "18", "0 10065", "-1 10065", "../0 10065", "18 1000", "18 0", "18 110065", "18 10065 1", "99999999999 10065", "21474 10065", "18 x"} {
		if user, service, ok := parseRelease(line); ok {
			t.Errorf("%q was taken as %d %d", line, user, service)
		}
	}
}

func FuzzParseRelease(f *testing.F) {
	f.Add("18 10065\n")
	f.Fuzz(func(t *testing.T, line string) {
		if user, service, ok := parseRelease(line); ok && (user < 1 || service < firstApp) {
			t.Fatalf("%q was taken as %d %d", line, user, service)
		}
	})
}

func TestUsesOnlyTheProfilesFiles(t *testing.T) {
	const dir = "/storage/emulated/18"
	const maps = "7f00-7f10 r--s 00000000 00:9f 42 "
	for name, tt := range map[string]struct {
		fd, maps string
		want     bool
	}{
		"the root":        {fd: dir, want: true},
		"a file":          {fd: dir + "/Download/a b.txt", want: true},
		"a deleted file":  {fd: dir + "/x (deleted)", want: true},
		"a mapped file":   {fd: "/dev/null", maps: maps + dir + "/a b.jpg\n", want: true},
		"a longer number": {fd: dir + "0/x", maps: maps + dir + "0/x\n"},
		"a shorter one":   {fd: "/storage/emulated/1/x"},
		"the owner's":     {fd: "/storage/emulated/0" + dir, maps: maps + "/storage/emulated/0" + dir + "\n"},
		"no file":         {fd: "socket:[18]", maps: "7f00-7f10 rw-p 00000000 00:00 0\n"},
	} {
		t.Run(name, func(t *testing.T) {
			proc := t.TempDir()
			if err := os.Mkdir(filepath.Join(proc, "fd"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tt.fd, filepath.Join(proc, "fd", "3")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(proc, "maps"), []byte(tt.maps), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := uses(proc, dir, nil); got != tt.want {
				t.Errorf("uses = %t", got)
			}
		})
	}
	if uses(filepath.Join(t.TempDir(), "gone"), dir, nil) {
		t.Error("a process that ended uses the files")
	}
}

func TestReleaseEndsOnlyAppsThatHoldTheFiles(t *testing.T) {
	t.Parallel()
	const service = 10065
	running := []holder{{1, 0}, {2, 1000}, {3, service}, {4, 10068}, {5, 1810068}}
	held := true
	holders := func(_ string, of func(int) bool) (out []holder) {
		for _, h := range running {
			if of(h.uid) && (h.uid != service || held) {
				out = append(out, h)
			}
		}
		return out
	}
	var ended []int
	if err := release("/x", service, holders, func(h holder) { ended = append(ended, h.pid); held = false }, time.Second); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ended, []int{4, 5}) {
		t.Fatalf("ended %v", ended)
	}
	ended = nil
	if err := release("/x", service, holders, func(h holder) { ended = append(ended, h.pid) }, time.Second); err != nil || ended != nil {
		t.Fatalf("a free storage: %v, ended %v", err, ended)
	}
	held = true
	if err := release("/x", service, holders, func(holder) {}, 50*time.Millisecond); err == nil {
		t.Fatal("a storage in use was called free")
	}
}

func TestAFileOnADetachedMountIsHeldToo(t *testing.T) {
	proc := t.TempDir()
	if err := os.Mkdir(filepath.Join(proc, "fd"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/Download/held.txt", filepath.Join(proc, "fd", "3")); err != nil {
		t.Fatal(err)
	}
	const dir = "/storage/emulated/18"
	if !uses(proc, dir, func(path string) bool { return path == filepath.Join(proc, "fd", "3") }) {
		t.Error("a file of the profile's file system isn't seen without its path")
	}
	if uses(proc, dir, func(string) bool { return false }) {
		t.Error("a file of another file system is seen")
	}
}

func TestFilesystemOfAProfile(t *testing.T) {
	mounts := []mount{{1, "0:9", "/mnt/user/18/emulated"}, {2, "0:9", "/mnt/user/0/emulated/18"}, {3, "0:7", "/mnt/user/1/emulated"}, {4, "0:12", "/mnt/user/18/emulated"}}
	if got := filesystem(mounts, 18); got != "0:12" {
		t.Errorf("profile 18 is on %q", got)
	}
	if got := filesystem(mounts, 8); got != "" {
		t.Errorf("profile 8 is on %q", got)
	}
}
