package calweb

import (
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/pim/recur"
)

// 1.13: what the week sends when an event is dragged – start and end as
// RFC 3339 instants (the view's zone, here Berlin) with timezone "" – for
// a series in another zone (New York) and for an all-day series, with
// each scope. The event keeps its own zone; the instant is what counts.
func TestDraggedSeries(t *testing.T) {
	ny := ics("BEGIN:VEVENT", "UID:ny", "DTSTAMP:20261101T100000Z",
		"DTSTART;TZID=America/New_York:20261102T090000", "DTEND;TZID=America/New_York:20261102T100000",
		"RRULE:FREQ=WEEKLY;COUNT=6", "SUMMARY:Call", "END:VEVENT")
	// The occurrence of 16 November (09:00 New York = 15:00 Berlin) moved
	// to 16:30–17:30 Berlin, i.e. 10:30–11:30 New York.
	in := Input{Start: "2026-11-16T15:30:00Z", End: "2026-11-16T16:30:00Z"}
	opt := EditOptions{Local: berlin, Now: now, NewUID: "ny-2"}

	res, changed, err := Edit(ny, "20261116T140000Z", recur.ScopeThis, in, opt)
	if err != nil || !changed {
		t.Fatalf("this: %v %v", changed, err)
	}
	has(t, res.Data, "RECURRENCE-ID;TZID=America/New_York:20261116T090000",
		"DTSTART;TZID=America/New_York:20261116T103000", "DTEND;TZID=America/New_York:20261116T113000")

	res, _, err = Edit(ny, "20261116T140000Z", recur.ScopeFollowing, in, opt)
	if err != nil || res.New == nil {
		t.Fatalf("following: %v", err)
	}
	has(t, res.Data, "RRULE:FREQ=WEEKLY;UNTIL=20261116T135959Z")
	has(t, res.New, "UID:ny-2", "DTSTART;TZID=America/New_York:20261116T103000",
		"DTEND;TZID=America/New_York:20261116T113000", "RRULE:FREQ=WEEKLY;COUNT=4")

	res, _, err = Edit(ny, "20261116T140000Z", recur.ScopeAll, in, opt)
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	// The whole series moves by the same 90 minutes, from its first day.
	has(t, res.Data, "DTSTART;TZID=America/New_York:20261102T103000", "DTEND;TZID=America/New_York:20261102T113000",
		"RRULE:FREQ=WEEKLY;COUNT=6")

	// An all-day series: one occurrence a day later, then this and following.
	day := ics("BEGIN:VEVENT", "UID:d", "DTSTAMP:20261101T100000Z", "DTSTART;VALUE=DATE:20261102",
		"DTEND;VALUE=DATE:20261103", "RRULE:FREQ=WEEKLY;UNTIL=20261214", "SUMMARY:Müll",
		"BEGIN:VALARM", "ACTION:DISPLAY", "TRIGGER:PT9H", "END:VALARM", "END:VEVENT")
	move := Input{Start: "2026-11-17", End: "2026-11-18", AllDay: true}
	res, _, err = Edit(day, "20261116", recur.ScopeThis, move, EditOptions{Local: berlin, Now: now})
	if err != nil {
		t.Fatalf("all-day this: %v", err)
	}
	has(t, res.Data, "RECURRENCE-ID;VALUE=DATE:20261116", "DTSTART;VALUE=DATE:20261117", "DTEND;VALUE=DATE:20261118")
	res, _, err = Edit(day, "20261116", recur.ScopeFollowing, move, EditOptions{Local: berlin, Now: now, NewUID: "d-2"})
	if err != nil || res.New == nil {
		t.Fatalf("all-day following: %v", err)
	}
	has(t, res.Data, "RRULE:FREQ=WEEKLY;UNTIL=20261115")
	has(t, res.New, "DTSTART;VALUE=DATE:20261117", "DTEND;VALUE=DATE:20261118", "TRIGGER:PT9H")
	if !strings.Contains(string(res.New), "UNTIL=2026121") {
		t.Errorf("the new series keeps its end: %s", res.New)
	}
}

// The form saves the whole series at another time together with its rule:
// a Monday series until 20 December becomes one on Tuesdays until the 27th.
// The page then shows the end that was chosen, not one shifted once more.
func TestWholeSeriesMovedWithNewRule(t *testing.T) {
	data := ics("BEGIN:VEVENT", "UID:w", "DTSTAMP:20261101T100000Z",
		"DTSTART;TZID=Europe/Berlin:20261130T090000", "DTEND;TZID=Europe/Berlin:20261130T100000",
		"RRULE:FREQ=WEEKLY;UNTIL=20261220T225959Z;BYDAY=MO", "SUMMARY:Team", "END:VEVENT")
	opt := EditOptions{Local: berlin, Now: now}
	open := func(in Input) View {
		t.Helper()
		res, changed, err := Edit(data, "20261130T080000Z", recur.ScopeAll, in, opt)
		if err != nil || !changed {
			t.Fatalf("edit: %v %v", changed, err)
		}
		v, err := Open(res.Data, "", berlin)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	repeat := func(day, until string) Opt[recur.Simple] {
		return Opt[recur.Simple]{Set: true, Value: &recur.Simple{Freq: "weekly", Interval: 1, ByDay: []string{day}, Until: until}}
	}
	v := open(Input{Start: "2026-12-01T09:00", End: "2026-12-01T10:00", Repeat: repeat("TU", "2026-12-27")})
	if v.Rule == nil || v.Rule.Until != "2026-12-27" || v.Occurrences == nil || *v.Occurrences != 4 {
		t.Errorf("with a new rule: %+v, %v occurrences", v.Rule, v.Occurrences)
	}
	// An hour later with the rule as it was: the same three, the same end.
	v = open(Input{Start: "2026-11-30T10:00", End: "2026-11-30T11:00", Repeat: repeat("MO", "2026-12-20")})
	if v.Rule == nil || v.Rule.Until != "2026-12-20" || v.Occurrences == nil || *v.Occurrences != 3 {
		t.Errorf("an hour later: %+v, %v occurrences", v.Rule, v.Occurrences)
	}
}

// The form names the rule with the end it shows; that end is saved, also
// when the days move and the rule stays the same. Dragging names no rule:
// there the end goes along.
func TestFormKeepsShownEnd(t *testing.T) {
	opt := EditOptions{Local: berlin, Now: now, NewUID: "n"}
	daily := &recur.Simple{Freq: "daily", Interval: 1, Until: "2026-12-20"}
	custom := &recur.Simple{Freq: "daily", Interval: 1, Custom: true}
	for _, c := range []struct {
		name, rule, occurrence string
		scope                  recur.Scope
		day                    string
		repeat                 *recur.Simple
		until                  string
		n                      int
	}{
		{"whole series", "FREQ=DAILY;UNTIL=20261220T225959Z", "20261214T080000Z", recur.ScopeAll, "16", daily, "2026-12-20", 5},
		{"end at the last start", "FREQ=DAILY;UNTIL=20261220T080000Z", "20261214T080000Z", recur.ScopeAll, "16", daily, "2026-12-20", 5},
		{"following", "FREQ=DAILY;UNTIL=20261220T225959Z", "20261215T080000Z", recur.ScopeFollowing, "17", daily, "2026-12-20", 4},
		{"a rule of another device", "FREQ=DAILY;BYMONTH=12;UNTIL=20261220T225959Z", "20261214T080000Z", recur.ScopeAll, "16", custom, "2026-12-20", 5},
		{"dragged", "FREQ=DAILY;UNTIL=20261220T225959Z", "20261214T080000Z", recur.ScopeAll, "16", nil, "2026-12-22", 7},
	} {
		data := ics("BEGIN:VEVENT", "UID:d", "DTSTAMP:20261101T100000Z", "DTSTART;TZID=Europe/Berlin:20261214T090000",
			"DTEND;TZID=Europe/Berlin:20261214T100000", "RRULE:"+c.rule, "SUMMARY:Kur", "END:VEVENT")
		// An hour later as well: the time alone must not cost the last day.
		in := Input{Start: "2026-12-" + c.day + "T10:00", End: "2026-12-" + c.day + "T11:00"}
		if c.repeat != nil {
			in.Repeat = Opt[recur.Simple]{Set: true, Value: c.repeat}
		}
		res, _, err := Edit(data, c.occurrence, c.scope, in, opt)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		out := res.Data
		if c.scope == recur.ScopeFollowing {
			out = res.New
		}
		v, err := Open(out, "", berlin)
		if err != nil {
			t.Fatal(err)
		}
		if v.Rule == nil || v.Rule.Until != c.until || v.Occurrences == nil || *v.Occurrences != c.n {
			t.Errorf("%s: %+v, %v occurrences, want until %s and %d", c.name, v.Rule, v.Occurrences, c.until, c.n)
		}
	}
}
