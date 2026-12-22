package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// 1.13: the reminders of events are planned in RAM and become hints of
// the account (calendar_reminders.go): due ones once, a late one dropped,
// hidden calendars and an account without hints left out, a push only
// when asked, /system names the newest for every role, the route shows
// only the account's own.
func TestCalendarReminders(t *testing.T) {
	ts, pim, _, _ := pimServer(t)
	bea := ts.signIn("bea", auth.RoleUser)
	s := ts.server
	c := s.reminders
	berlin, _ := time.LoadLocation("Europe/Berlin")
	clock := time.Date(2026, 11, 20, 9, 0, 0, 0, berlin)
	var mu sync.Mutex
	set := func(t time.Time) { mu.Lock(); clock = t; mu.Unlock() }
	var pushed []string
	c.deps.Store(&reminderDeps{
		store:  pim,
		users:  func() []string { return []string{"alex", "bea"} },
		prefs:  s.reminderPrefsOf,
		hidden: s.pimDataArea().hiddenCalendars,
		push:   func(user string, r firedReminder) { pushed = append(pushed, user+":"+r.Title) },
		now:    func() time.Time { mu.Lock(); defer mu.Unlock(); return clock },
	})

	post := func(client *http.Client, cal string, ev map[string]any) {
		t.Helper()
		if res, body := ts.do(client, "POST", "/api/v1/calendar/events", map[string]any{"calendar": cal, "event": ev}); res.StatusCode != http.StatusCreated {
			t.Fatalf("create: %d %s", res.StatusCode, body)
		}
	}
	// 10:00 with 60 and 15 minutes before; all day tomorrow at 09:00 on the day; bea's own.
	post(ts.client, "privat", map[string]any{"title": "Zahnarzt", "start": "2026-11-20T10:00", "end": "2026-11-20T11:00",
		"timezone": "Europe/Berlin", "alarms": []int{60, 15}})
	post(ts.client, "privat", map[string]any{"title": "Müll", "start": "2026-11-21", "end": "2026-11-22", "allDay": true, "alarms": []int{-540}})
	post(ts.client, "privat", map[string]any{"title": "Früher", "start": "2026-11-20T08:00", "end": "2026-11-20T08:30",
		"timezone": "Europe/Berlin", "alarms": []int{30}})
	post(bea, "privat", map[string]any{"title": "Bea", "start": "2026-11-20T09:05", "end": "2026-11-20T10:00",
		"timezone": "Europe/Berlin", "alarms": []int{5}})
	// A hidden calendar is not planned.
	if res, body := ts.do(ts.client, "POST", "/api/v1/calendar/calendars", map[string]any{"name": "Versteckt"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("calendar: %d %s", res.StatusCode, body)
	}
	post(ts.client, "versteckt", map[string]any{"title": "Geheim", "start": "2026-11-20T09:30", "end": "2026-11-20T10:00",
		"timezone": "Europe/Berlin", "alarms": []int{0}})
	if res, _ := ts.do(ts.client, "PUT", "/api/v1/preferences/calendar", map[string]any{"hidden": []string{"versteckt"}}); res.StatusCode != http.StatusNoContent {
		t.Fatal("hide")
	}

	c.replan("")
	c.planDirty()
	c.fire()
	got := func(client *http.Client) []string {
		t.Helper()
		res, body := ts.do(client, "GET", "/api/v1/calendar/reminders", nil)
		var v struct {
			Reminders []firedReminder `json:"reminders"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal(body, &v) != nil {
			t.Fatalf("reminders: %d %s", res.StatusCode, body)
		}
		var out []string
		for _, r := range v.Reminders {
			out = append(out, r.Title+"/"+time.Duration(r.Minutes*int(time.Minute)).String())
		}
		return out
	}
	// 09:00: the hour before the dentist; "Früher" (07:30) was due too long ago.
	if g := strings.Join(got(ts.client), ","); g != "Zahnarzt/1h0m0s" {
		t.Fatalf("09:00: %s", g)
	}
	if g := got(bea); len(g) != 1 || g[0] != "Bea/5m0s" {
		t.Fatalf("bea: %v", g)
	}
	// /system names the newest for every role.
	res, body := ts.do(bea, "GET", "/api/v1/system", nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"remindersLatest":"`) {
		t.Fatalf("system: %s", body)
	}
	// Planned again (a change) and fired again at the same time: nothing twice.
	c.replan("alex")
	c.planDirty()
	c.fire()
	if g := got(ts.client); len(g) != 1 {
		t.Fatalf("twice: %v", g)
	}
	// 09:45 and the next day at 09:00 (the all-day event on its day).
	set(time.Date(2026, 11, 20, 9, 45, 30, 0, berlin))
	c.fire()
	if g := strings.Join(got(ts.client), ","); g != "Zahnarzt/1h0m0s,Zahnarzt/15m0s" {
		t.Fatalf("09:45: %s", g)
	}
	// The next day: the plan slides (made again), older hints than 12 h are gone.
	// The all-day event is on the day in the zone of the NAS (the store's,
	// time.Local – UTC in CI), its alarm at 09:00 there.
	set(time.Date(2026, 11, 21, 9, 0, 0, 0, pim.Zone()))
	c.replan("")
	c.planDirty()
	c.fire()
	if g := strings.Join(got(ts.client), ","); g != "Müll/-9h0m0s" {
		t.Fatalf("next day: %s", g)
	}
	if len(pushed) != 0 {
		t.Fatalf("pushed without asking: %v", pushed)
	}

	// From here on the 22nd in Berlin: later than the step above in any zone of the NAS.
	// Push asked for, hints off: the hidden calendar stays hidden (merged).
	if res, _ := ts.do(ts.client, "PUT", "/api/v1/preferences/calendar", map[string]any{"reminderPush": true, "reminderHints": false}); res.StatusCode != http.StatusNoContent {
		t.Fatal("prefs")
	}
	if h := s.pimDataArea().hiddenCalendars("alex"); len(h) != 1 || h[0] != "versteckt" {
		t.Fatalf("hidden lost: %v", h)
	}
	post(ts.client, "privat", map[string]any{"title": "Anruf", "start": "2026-11-22T10:00", "end": "2026-11-22T10:30",
		"timezone": "Europe/Berlin", "alarms": []int{10}})
	c.planDirty()
	set(time.Date(2026, 11, 22, 9, 50, 0, 0, berlin))
	c.fire()
	if len(pushed) != 1 || pushed[0] != "alex:Anruf" {
		t.Fatalf("push: %v", pushed)
	}
	if g := strings.Join(got(ts.client), ","); strings.Contains(g, "Anruf") {
		t.Fatalf("a hint without hints: %v", g)
	}
	if res, _ := ts.do(ts.client, "PUT", "/api/v1/preferences/calendar", map[string]any{"reminderPush": "ja"}); res.StatusCode != http.StatusBadRequest {
		t.Fatal("a push that is no boolean")
	}

	// The volume not there yet: the plan stays due and is made once it is.
	var away atomic.Bool
	away.Store(true)
	d := *c.deps.Load()
	d.available = func() bool { return !away.Load() }
	c.deps.Store(&d)
	post(bea, "privat", map[string]any{"title": "Später", "start": "2026-11-22T11:00", "end": "2026-11-22T11:30",
		"timezone": "Europe/Berlin", "alarms": []int{5}})
	c.replan("bea")
	if !c.planDirty() {
		t.Fatal("a plan without the volume counts as done")
	}
	away.Store(false)
	if c.planDirty() {
		t.Fatal("not planned once the volume is there")
	}
	set(time.Date(2026, 11, 22, 10, 55, 0, 0, berlin))
	c.fire()
	if g := got(bea); len(g) != 1 || g[0] != "Später/5m0s" {
		t.Fatalf("after the volume came: %v", g)
	}

	// The account deleted: nothing kept.
	c.forget("alex")
	if c.latest("alex") != "" {
		t.Fatal("forgotten account keeps hints")
	}
	_ = pimstore.Calendar
}

// "Nur diesen Termin" to a later time keeps the occurrence's id (its
// RECURRENCE-ID): a reminder already given for the old time must not stop
// the one of the new time. The same due time never gives a second one.
func TestReminderAfterMovingOneOccurrence(t *testing.T) {
	ts, pim, _, _ := pimServer(t)
	c := ts.server.reminders
	var pushed []string
	at := func(hour, minute int) {
		now := time.Date(2026, 11, 20, hour, minute, 0, 0, time.UTC)
		c.deps.Store(&reminderDeps{
			store:  pim,
			users:  func() []string { return []string{"alex"} },
			prefs:  func(string) reminderPrefs { return reminderPrefs{hints: true, push: true} },
			hidden: func(string) []string { return nil },
			push:   func(_ string, r firedReminder) { pushed = append(pushed, r.At.UTC().Format("15:04")) },
			now:    func() time.Time { return now },
		})
		c.replan("alex")
		if c.planDirty() {
			t.Fatal("not planned")
		}
		c.fire()
	}
	const name = "runde.ics"
	path := "/api/v1/calendar/events/" + pimstore.DefaultCalendar + "/" + name
	obj, err := pim.Put(pimstore.Calendar, "alex", pimstore.DefaultCalendar, name, []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//x//y//EN\r\nBEGIN:VEVENT\r\nUID:runde\r\nDTSTAMP:20261101T000000Z\r\n"+
		"DTSTART:20261119T090000Z\r\nDTEND:20261119T100000Z\r\nRRULE:FREQ=DAILY;COUNT=5\r\nSUMMARY:Runde\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:x\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"), pimstore.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	etag := obj.ETag
	move := func(start, end string) {
		t.Helper()
		var w eventWritten
		res, body := ts.do(ts.client, "PUT", path, map[string]any{"etag": etag, "scope": "this", "occurrence": "20261120T090000Z",
			"event": map[string]any{"start": "2026-11-20T" + start, "end": "2026-11-20T" + end, "timezone": "UTC"}})
		if res.StatusCode != http.StatusOK || json.Unmarshal(body, &w) != nil {
			t.Fatalf("move: %d %s", res.StatusCode, body)
		}
		etag = w.ETag
	}
	at(8, 46)
	at(8, 47) // planned again: the same due time
	if !slices.Equal(pushed, []string{"08:45"}) {
		t.Fatalf("first reminder: %v", pushed)
	}
	move("09:05", "10:05")
	at(8, 51)
	if !slices.Equal(pushed, []string{"08:45", "08:50"}) {
		t.Fatalf("after moving the occurrence: %v", pushed)
	}
	// Back again within the grace: 08:45 was given already.
	move("09:00", "10:00")
	at(8, 52)
	if !slices.Equal(pushed, []string{"08:45", "08:50"}) {
		t.Fatalf("after moving it back: %v", pushed)
	}
}

const sameUIDEvent = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//x//y//EN\r\nBEGIN:VEVENT\r\nUID:same-uid@example.org\r\nDTSTAMP:20261101T000000Z\r\nDTSTART:20261120T090000Z\r\nDTEND:20261120T100000Z\r\nSUMMARY:Termin-%s\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:x\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

// Unabhängige Durchsicht 1.13, A-2: two accounts with an event of the same
// file name in calendars of the same id each get their reminder, and a
// forgotten account leaves nothing that stops a new one of the name.
func TestReminderKeyPerAccount(t *testing.T) {
	ts, pim, _, _ := pimServer(t)
	ts.signIn("bea", auth.RoleUser)
	c := ts.server.reminders
	clock := time.Date(2026, 11, 20, 8, 45, 30, 0, time.UTC)
	var mu sync.Mutex
	var pushed []string
	deps := func(now time.Time) *reminderDeps {
		return &reminderDeps{
			store:  pim,
			users:  func() []string { return []string{"alex", "bea"} },
			prefs:  func(string) reminderPrefs { return reminderPrefs{hints: true, push: true} },
			hidden: func(string) []string { return nil },
			push: func(user string, r firedReminder) {
				mu.Lock()
				pushed = append(pushed, user+":"+r.Title)
				mu.Unlock()
			},
			now: func() time.Time { return now },
		}
	}
	c.deps.Store(deps(clock.Add(-2 * time.Minute)))
	for _, u := range []string{"alex", "bea"} {
		if _, err := pim.Put(pimstore.Calendar, u, pimstore.DefaultCalendar, "same-uid@example.org.ics", []byte(fmt.Sprintf(sameUIDEvent, u)), pimstore.PutOptions{}); err != nil {
			t.Fatalf("put %s: %v", u, err)
		}
	}
	c.replan("")
	c.planDirty()
	c.deps.Store(deps(clock))
	c.fire()
	mu.Lock()
	got := slices.Sorted(slices.Values(pushed))
	mu.Unlock()
	if !slices.Equal(got, []string{"alex:Termin-alex", "bea:Termin-bea"}) {
		t.Fatalf("each account its reminder: %v", got)
	}
	// Forgotten: nothing of bea stays in what was sent; alex's stays.
	c.forget("bea")
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.sent) != 1 {
		t.Fatalf("sent after forget: %d keys", len(c.sent))
	}
	for key := range c.sent {
		if !strings.HasPrefix(key, reminderKeyPrefix("alex")) {
			t.Fatalf("key of another account kept: %q", key)
		}
	}
}
