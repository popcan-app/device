//go:build it && linux

package it

import (
	"regexp"
	"strings"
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
