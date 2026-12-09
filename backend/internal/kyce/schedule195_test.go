package kyce

import (
	"strings"
	"testing"
	"time"
)

// 0.27 forms of "when" (Android jobs.Schedules): several weekdays, monthly
// on a day or the last day, the German twins and a dotted date.
func TestWhenFormsOf027(t *testing.T) {
	for when, want := range map[string]time.Time{
		// Wednesday 9 December 2026, 10:00.
		"weekly mo,mi,fr 07:30":        at(2026, 12, 11, 7, 30),
		"weekly mo,mi,fr 11:00":        at(2026, 12, 9, 11, 0),
		"wöchentlich Mo, Mi, Fr 18:00": at(2026, 12, 9, 18, 0),
		"wöchentlich so 08:00":         at(2026, 12, 13, 8, 0),
		"monthly 1 08:00":              at(2027, 1, 1, 8, 0),
		"monthly 9 11:00":              at(2026, 12, 9, 11, 0),
		"monatlich 31 08:00":           at(2026, 12, 31, 8, 0),
		"monthly last 08:00":           at(2026, 12, 31, 8, 0),
		"monatlich letzter 08:00":      at(2026, 12, 31, 8, 0),
		"monatlich 1. um 08:00 Uhr":    at(2027, 1, 1, 8, 0),
		"täglich 07:30":                at(2026, 12, 10, 7, 30),
		"täglich um 7:30 Uhr":          at(2026, 12, 10, 7, 30),
		"werktags 07:30":               at(2026, 12, 10, 7, 30),
		"alle 2h":                      at(2026, 12, 9, 12, 0),
		"alle 30 Minuten":              at(2026, 12, 9, 10, 30),
		"in 2 Stunden":                 at(2026, 12, 9, 12, 0),
		"24.12.2026 18:00":             at(2026, 12, 24, 18, 0),
		"24.12.2026, 18:00 Uhr":        at(2026, 12, 24, 18, 0),
		"2026-12-24 18:00":             at(2026, 12, 24, 18, 0),
	} {
		if got := nextOf(t, when); !got.Equal(want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
}

// A day past the end of a month runs on its last day; "last" always does.
func TestMonthlyAtTheEndOfAMonth(t *testing.T) {
	cases := []struct {
		when string
		from time.Time
		want time.Time
	}{
		{"monthly 31 08:00", at(2027, 1, 31, 9, 0), at(2027, 2, 28, 8, 0)},
		{"monthly 31 08:00", at(2028, 1, 31, 9, 0), at(2028, 2, 29, 8, 0)},
		{"monthly 30 08:00", at(2027, 1, 30, 9, 0), at(2027, 2, 28, 8, 0)},
		{"monthly 30 08:00", at(2027, 2, 28, 9, 0), at(2027, 3, 30, 8, 0)},
		{"monthly 31 08:00", at(2027, 3, 31, 9, 0), at(2027, 4, 30, 8, 0)},
		{"monthly last 08:00", at(2027, 2, 1, 9, 0), at(2027, 2, 28, 8, 0)},
		{"monthly last 08:00", at(2028, 2, 29, 9, 0), at(2028, 3, 31, 8, 0)},
		{"monthly 29 08:00", at(2027, 2, 28, 9, 0), at(2027, 3, 29, 8, 0)},
	}
	for _, c := range cases {
		w, err := ParseWhen(c.when, schedNow, berlin)
		if err != nil {
			t.Fatal(err)
		}
		if got := w.Next(schedNow, c.from, berlin); !got.Equal(c.want) {
			t.Errorf("%s from %v: %v, want %v", c.when, c.from, got, c.want)
		}
	}
}

// Across the changes of daylight saving time the local time stays, and
// each day runs exactly once: in spring a time in the skipped hour runs an
// hour later, in autumn a time of the doubled hour runs once.
func TestScheduleAcrossDaylightSaving(t *testing.T) {
	w, _ := ParseWhen("weekly so,mo 02:30", schedNow, berlin)
	// Sunday 28 March 2027 is the spring change (02:00 → 03:00).
	got := w.Next(schedNow, at(2027, 3, 27, 12, 0), berlin)
	if got.Day() != 28 || got.Hour() != 3 || got.Minute() != 30 {
		t.Fatalf("spring: %v", got)
	}
	if after := w.Next(schedNow, got.Add(30*time.Second), berlin); !after.Equal(at(2027, 3, 29, 2, 30)) {
		t.Fatalf("spring, next: %v", after)
	}
	daily, _ := ParseWhen("daily 07:30", schedNow, berlin)
	if got := daily.Next(schedNow, at(2027, 10, 30, 8, 0), berlin); !got.Equal(at(2027, 10, 31, 7, 30)) || got.Sub(at(2027, 10, 30, 7, 30)) != 25*time.Hour {
		t.Fatalf("autumn daily: %v", got)
	}
	// Sunday 31 October 2027, 03:00 → 02:00: 02:30 happens twice; the
	// schedule fires once that day.
	s := Schedule{ID: "a", When: "daily 02:30", Created: schedNow, Anchor: schedNow}
	two, _ := ParseWhen(s.When, schedNow, berlin)
	s.Next = two.Next(schedNow, at(2027, 10, 30, 12, 0), berlin)
	first := s.Next
	if first.In(berlin).Day() != 31 || first.In(berlin).Hour() != 2 {
		t.Fatalf("autumn: %v", first)
	}
	s.Fired("", false, first, berlin)
	if s.Next.In(berlin).Day() != 1 || s.Next.In(berlin).Hour() != 2 || s.Next.In(berlin).Minute() != 30 {
		t.Fatalf("autumn: second run %v after %v", s.Next, first)
	}
	s.Fired("", false, s.Next, berlin)
	if s.Next.In(berlin).Day() != 2 {
		t.Fatalf("autumn: third run %v", s.Next)
	}
}

func TestRhythmInGermanAndForm(t *testing.T) {
	for when, want := range map[string]string{
		"daily 07:30":                 "Täglich um 07:30",
		"weekdays 07:30":              "Werktags um 07:30",
		"weekly mo,mi,fr 18:00":       "Mo, Mi, Fr um 18:00",
		"weekly fr 18:00":             "Jeden Freitag um 18:00",
		"weekly mo,di,mi,do,fr 18:00": "Werktags um 18:00",
		"every 2h":                    "Alle 2 Stunden",
		"every 1h":                    "Jede Stunde",
		"every 45m":                   "Alle 45 Minuten",
		"every 1d":                    "Jeden Tag",
		"monthly 1 08:00":             "Monatlich am 1. um 08:00",
		"monthly last 08:00":          "Monatlich am letzten Tag um 08:00",
		"2026-12-24T18:00":            "Am 24.12.2026 um 18:00",
	} {
		w, err := ParseWhen(when, schedNow, berlin)
		if err != nil {
			t.Fatal(when, err)
		}
		if got := w.Describe(berlin); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	w, _ := ParseWhen("weekly mo,mi,fr 18:00", schedNow, berlin)
	if f := w.Form(berlin); f.Repeat != "weekly" || f.Time != "18:00" || strings.Join(f.Days, ",") != "mo,mi,fr" {
		t.Fatalf("%+v", f)
	}
	w, _ = ParseWhen("every 90m", schedNow, berlin)
	if f := w.Form(berlin); f.Every != 90 || f.Unit != "m" {
		t.Fatalf("%+v", f)
	}
	w, _ = ParseWhen("24.12.2026 18:00", schedNow, berlin)
	if f := w.Form(berlin); f.Date != "2026-12-24" || f.Time != "18:00" {
		t.Fatalf("%+v", f)
	}
	if got := GermanTime(at(2026, 12, 10, 7, 30), berlin); got != "Do 10.12.2026, 07:30" {
		t.Fatalf("%q", got)
	}
}

func TestWhenErrorsAreGerman(t *testing.T) {
	for bad, want := range map[string]string{
		"":                 "Es fehlt, wann",
		"every 10m":        "mindestens alle 15 Minuten",
		"weekly xx 07:30":  "Wochentage",
		"monthly 40 08:00": "Tag im Monat",
		"morgen":           "Nicht verstanden",
		"01.12.2026 10:00": "schon vorbei",
		"daily 24:00":      "Uhrzeit",
	} {
		_, err := ParseWhen(bad, schedNow, berlin)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", bad, err, want)
		}
	}
}

// The person changes a schedule: new rhythm, title, project; runs stay.
func TestUpdateScheduleKeepsItsRuns(t *testing.T) {
	s := testStore(t)
	x, err := s.CreateSchedule(ScheduleArgs{When: "daily 07:30", Prompt: "Wetter"}, "", schedNow, berlin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.NoteFired(x.ID, "c1", "", true, schedNow, berlin); err != nil {
		t.Fatal(err)
	}
	y, err := s.UpdateSchedule(x.ID, ScheduleArgs{When: "monthly last 08:00", Prompt: "Monatsbericht", Title: "Bericht"}, schedNow, berlin)
	if err != nil {
		t.Fatal(err)
	}
	if y.Runs != 1 || y.Title != "Bericht" || !y.Next.Equal(at(2026, 12, 31, 8, 0)) || y.LastRun != "c1" || y.ID != x.ID {
		t.Fatalf("%+v", y)
	}
	if _, err := s.UpdateSchedule(x.ID, ScheduleArgs{When: "every 5m", Prompt: "x"}, schedNow, berlin); err == nil {
		t.Fatal("accepted every 5m")
	}
	if _, err := s.UpdateSchedule("0123456789abcdef", ScheduleArgs{When: "daily 07:30", Prompt: "x"}, schedNow, berlin); err == nil {
		t.Fatal("changed a missing schedule")
	}
}
