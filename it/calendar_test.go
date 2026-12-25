//go:build it && linux

package it

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func probeCalendar(t *testing.T, marker string) {
	t.Helper()
	since := time.Now().Add(-time.Second).UnixMilli()
	id := probe(t, 0, url.Values{"calendar": {marker}})
	line := probeLog(t, since, func(s string) bool { return strings.HasPrefix(s, "PROBE calendar "+id) }, time.Minute)
	if !strings.HasSuffix(line, " done") {
		t.Fatal(line)
	}
}

func TestCalendarsOfOtherAccounts(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 5*time.Minute)
	const marker = "marker-7c1f"
	if _, err := dev.CalendarPushCalendars(ctx, proto.CalendarsPush{Calendars: []proto.Calendar{{ID: "mine", Name: "Mine"}}}); err != nil {
		t.Fatal(err)
	}
	probeCalendar(t, marker)
	t.Cleanup(func() {
		probeCalendar(t, "drop")
		_, _ = dev.CalendarReset(ctxFor(t, time.Minute))
	})

	all, err := dev.CalendarAccounts(ctx)
	if err != nil || all.Truncated {
		t.Fatalf("calendar.accounts: %+v %v", all, err)
	}
	named := func(name string) proto.AccountCalendar {
		i := slices.IndexFunc(all.Calendars, func(c proto.AccountCalendar) bool { return c.Name == name })
		if i < 0 {
			t.Fatalf("no calendar %s in %+v", name, all.Calendars)
		}
		return all.Calendars[i]
	}
	local, remote, mine := named("probe-local"), named("probe-remote"), named("Mine")
	if !local.Synced || local.Visible || local.Account != "probe-local" || local.AccountType != "LOCAL" || remote.Synced || !mine.Synced {
		t.Errorf("%+v %+v %+v", local, remote, mine)
	}
	old, err := dev.CalendarCalendars(ctx)
	if err != nil || slices.ContainsFunc(old.Calendars, func(c proto.Calendar) bool { return strings.HasPrefix(c.Name, "probe-") }) {
		t.Errorf("calendar.calendars: %+v %v", old, err)
	}

	var got []proto.CalendarEntry
	pages, after := 0, int64(0)
	for more := true; more; pages++ {
		page, err := dev.CalendarEvents(ctx, proto.CalendarEventsQuery{Calendar: local.LocalID, After: after, Limit: 50})
		if err != nil || len(page.Events) == 0 || len(page.Events) > 50 {
			t.Fatalf("calendar.events after %d: %d events, %v", after, len(page.Events), err)
		}
		got, more, after = append(got, page.Events...), page.More, page.Events[len(page.Events)-1].LocalID
	}
	if len(got) != 124 || pages != 3 {
		t.Fatalf("%d events in %d pages", len(got), pages)
	}
	if e := got[0].Event; e.Title != marker || e.LocalCalendarID != local.LocalID || e.End-e.Start != time.Hour.Milliseconds() || e.Timezone != "Europe/Berlin" {
		t.Errorf("%+v", e)
	}
	if e := got[1].Event; e.RRule != "FREQ=WEEKLY;COUNT=3" || e.Duration == "" {
		t.Errorf("%+v", e)
	}
	const week = 7 * 24 * time.Hour
	series, moved, gone := got[1], got[2].Event, got[3].Event
	if moved.OriginalID != series.LocalID || moved.OriginalStart != series.Event.Start+week.Milliseconds() || moved.Start != moved.OriginalStart+2*time.Hour.Milliseconds() || !moved.Free {
		t.Errorf("a moved occurrence: %+v", moved)
	}
	if gone.OriginalID != series.LocalID || gone.OriginalStart != series.Event.Start+2*week.Milliseconds() || gone.Status != "cancelled" {
		t.Errorf("a cancelled occurrence: %+v", gone)
	}
	if series.Event.OriginalID != 0 || series.Event.Free {
		t.Errorf("%+v", series.Event)
	}
	if e := got[4].Event; len(e.Title) != 1000 || len(e.Description) != 4000 {
		t.Errorf("a title of %d and a description of %d", len(e.Title), len(e.Description))
	}
	if page, err := dev.CalendarEvents(ctx, proto.CalendarEventsQuery{Calendar: remote.LocalID}); err != nil || len(page.Events) != 0 || page.More {
		t.Errorf("an empty calendar: %+v %v", page, err)
	}
	if _, err := dev.CalendarEvents(ctx, proto.CalendarEventsQuery{Calendar: 1 << 40}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Errorf("an unknown calendar: %v", err)
	}
}
