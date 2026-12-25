//go:build it && linux

package it

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

var (
	freezes    = regexp.MustCompile(`(?i)freez(e|ing) (binder|\d)`)
	killsProbe = regexp.MustCompile(`^Killing \d+:` + regexp.QuoteMeta(probePkg) + `/`)
)

func TestStoppedAppsAreNotFrozenInBinder(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	user := cloneProfile(t, "it-frozen", true)
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{Package: probePkg, User: user}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	for _, step := range []struct {
		name string
		user int
		do   func() error
	}{
		{"apps.stop", 0, func() error {
			_, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg})
			return err
		}},
		{"apps.stop in the profile", user, func() error {
			_, err := dev.AppsStop(ctx, proto.PackageRef{Package: probePkg, User: user})
			return err
		}},
		{"apps.clearData in the profile", user, func() error {
			_, err := dev.AppsClearData(ctx, proto.PackageRef{Package: probePkg, User: user})
			return err
		}},
		{"profiles.remove", user, func() error {
			_, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: user})
			return err
		}},
	} {
		since := time.Now().UnixMilli()
		if _, err := dev.AppsLaunch(ctx, proto.AppLaunch{Package: probePkg, User: step.user}); err != nil {
			t.Fatalf("%s: apps.launch: %v", step.name, err)
		}
		eventually(t, 30*time.Second, "the probe runs before "+step.name, func() bool {
			r, err := dev.AppsRunning(ctx, proto.AppsRunning{Package: probePkg, User: &step.user})
			return err == nil && len(r.Processes) > 0
		})
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		amEntry(t, since, killsProbe.MatchString, 30*time.Second)
		r, err := dev.LogsRead(ctx, proto.LogFilter{Tag: "ActivityManager", Since: since, Max: 5000, Buffers: []string{"main", "system"}})
		if err != nil {
			t.Fatalf("logs.read: %v", err)
		}
		for _, e := range r.Entries {
			if freezes.MatchString(e.Message) {
				t.Errorf("%s: %s", step.name, strings.TrimSpace(e.Message))
			}
		}
	}
}

func TestBinderRefusesTheFreezer(t *testing.T) {
	phase(t, "")
	since := time.Now().UnixMilli() - 1000
	prefix := "PROBE binder " + probe(t, 0, url.Values{"binder": {""}}) + " "
	got := strings.TrimPrefix(probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, prefix) }, 60*time.Second), prefix)
	t.Log(got)
	answers := map[string]int{}
	for _, f := range strings.Fields(got) {
		name, value, _ := strings.Cut(f, "=")
		n, err := strconv.Atoi(value)
		if err != nil {
			t.Fatalf("probe: %q", got)
		}
		answers[name] = n
	}
	for name, want := range map[string]syscall.Errno{
		"version": 0, "version-high": 0, "freeze": syscall.EPERM, "freeze-high": syscall.EPERM, "state": syscall.EPERM, "state-high": syscall.EPERM,
	} {
		if n, ok := answers[name]; !ok || n != int(want) {
			t.Errorf("%s: errno %d, want %d (%q)", name, n, want, got)
		}
	}
	for _, name := range []string{"freeze-32", "state-32"} {
		if n, ok := answers[name]; ok && n != int(syscall.EPERM) && n != -1 {
			t.Errorf("%s: errno %d, want %d or no 32-bit calls at all (%q)", name, n, syscall.EPERM, got)
		}
	}
}
