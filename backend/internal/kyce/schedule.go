package kyce

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Schedules are tasks Kyce runs by itself at a time (docs/KYCE-AGENT-SPEC.md
// "Zeitpläne"). titand wakes the account's Kyce at Next; each run is a
// fresh task without history in its own chat "Geplant · Titel", the named
// skills loaded before the task; the result comes as a notification. A
// scheduled run asks before every action with an effect and cannot create,
// resume or start schedules.
const (
	ScheduleMax      = 30
	scheduleMinEvery = 15 * time.Minute
	scheduleMaxAhead = 366 * 24 * time.Hour
	scheduleMaxEvery = 31 * 24 * time.Hour
	schedulePrompt   = 4000
	scheduleSkills   = 5
)

// When is a parsed "when": once at a time, every n, daily, on weekdays,
// weekly on some days or monthly on a day at a local time.
type When struct {
	Kind  string // once, every, daily, weekdays, weekly, monthly
	At    time.Time
	Every time.Duration
	Hour  int
	Min   int
	// Days of "weekly": bit 0 Monday … bit 6 Sunday.
	Days int
	// MonthDay of "monthly": 1–31, 0 the last day; a day past the end of
	// a month runs on its last day.
	MonthDay int
}

// Once tells whether the schedule runs one time only.
func (w When) Once() bool { return w.Kind == "once" }

// dayBit is the bit of a weekday in When.Days (Monday first).
func dayBit(d time.Weekday) int { return 1 << ((int(d) + 6) % 7) }

// On tells whether a weekly schedule runs on d.
func (w When) On(d time.Weekday) bool { return w.Days&dayBit(d) != 0 }

// Next is the next run strictly after now; for "once" the time itself.
// "every" steps from anchor; the clock kinds keep the local time across
// daylight saving changes (a time that does not exist that night, in the
// hour skipped in spring, runs an hour later).
func (w When) Next(anchor, now time.Time, zone *time.Location) time.Time {
	switch w.Kind {
	case "once":
		return w.At
	case "every":
		if anchor.After(now) {
			return anchor
		}
		steps := now.Sub(anchor)/w.Every + 1
		return anchor.Add(steps * w.Every)
	}
	after := now.In(zone)
	if w.Kind == "monthly" {
		y, m := after.Year(), after.Month()
		for i := 0; i < 14; i++ {
			first := time.Date(y, m+time.Month(i), 1, 12, 0, 0, 0, zone)
			last := daysIn(first.Year(), first.Month())
			day := w.MonthDay
			if day == 0 || day > last {
				day = last
			}
			t := time.Date(first.Year(), first.Month(), day, w.Hour, w.Min, 0, 0, zone)
			if t.After(after) {
				return t
			}
		}
		return now.Add(31 * 24 * time.Hour)
	}
	for i := 0; i < 9; i++ {
		d := time.Date(after.Year(), after.Month(), after.Day()+i, 12, 0, 0, 0, zone)
		t := time.Date(d.Year(), d.Month(), d.Day(), w.Hour, w.Min, 0, 0, zone)
		if !t.After(after) {
			continue
		}
		wd := t.Weekday()
		if w.Kind == "weekdays" && (wd == time.Saturday || wd == time.Sunday) {
			continue
		}
		if w.Kind == "weekly" && !w.On(wd) {
			continue
		}
		return t
	}
	return now.Add(24 * time.Hour)
}

func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 12, 0, 0, 0, time.UTC).Day()
}

// weekdayNames know the short and long names in German and English.
var weekdayNames = func() map[string]time.Weekday {
	names := [][]string{
		{"so", "su", "sun", "sonntag", "sunday"},
		{"mo", "mon", "montag", "monday"},
		{"di", "tu", "tue", "dienstag", "tuesday"},
		{"mi", "we", "wed", "mittwoch", "wednesday"},
		{"do", "th", "thu", "donnerstag", "thursday"},
		{"fr", "fri", "freitag", "friday"},
		{"sa", "sat", "samstag", "saturday"},
	}
	m := map[string]time.Weekday{}
	for i, list := range names {
		for _, n := range list {
			m[n] = time.Weekday(i)
		}
	}
	return m
}()

// Short German weekdays, Monday first (the machine form of "weekly" and
// what the person sees).
var (
	weekShort = []string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"}
	weekLong  = []string{"Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag", "Sonntag"}
)

var (
	whenIn     = regexp.MustCompile(`^(in|every|alle) (\d{1,6}) ?(m|min|minute|minuten|h|std|stunde|stunden|d|tag|tage|tagen)$`)
	whenClock  = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	whenISO    = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})[t ](\d{1,2}:\d{2})(?::\d{2})?$`)
	whenDotted = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})(?:,| |, )(\d{1,2}:\d{2})$`)
	whenComma  = regexp.MustCompile(` ?, ?`)
	spaces     = regexp.MustCompile(`\s+`)
)

// whenForms are the forms named in errors (German forms; the English ones
// of the specification work as well).
const whenForms = "„in 30m“, „alle 2h“ (mindestens 15 Minuten), „täglich 07:30“, „werktags 07:30“, „wöchentlich mo,mi,fr 07:30“, „monatlich 1 08:00“, „monatlich letzter 08:00“ oder „24.12.2026 18:00“"

func clockOf(s string) (int, int, error) {
	m := whenClock.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, errors.New("Uhrzeit als HH:MM, z. B. 07:30")
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	if h > 23 || min > 59 {
		return 0, 0, errors.New("Uhrzeit als HH:MM, z. B. 07:30")
	}
	return h, min, nil
}

func onceAt(y int, mo time.Month, d int, clock string, now time.Time, zone *time.Location) (When, error) {
	h, min, err := clockOf(clock)
	if err != nil {
		return When{}, err
	}
	at := time.Date(y, mo, d, h, min, 0, 0, zone)
	if at.Year() != y || at.Month() != mo || at.Day() != d {
		return When{}, errors.New("Datum nicht verstanden: " + whenForms)
	}
	if !at.After(now) {
		return When{}, errors.New("Der Zeitpunkt ist schon vorbei")
	}
	if at.Sub(now) > scheduleMaxAhead {
		return When{}, errors.New("Höchstens ein Jahr im Voraus")
	}
	return When{Kind: "once", At: at}, nil
}

// ParseWhen parses "when" at now; errors in German name the allowed forms.
// Machine forms (docs/KYCE-AGENT-SPEC.md) and their German twins: in 30m,
// every 2h / alle 2h, daily / täglich, weekdays / werktags, weekly /
// wöchentlich mo,mi,fr, monthly / monatlich 1 (or last / letzter),
// 2026-12-24T18:00 / 24.12.2026 18:00.
func ParseWhen(raw string, now time.Time, zone *time.Location) (When, error) {
	w := spaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), " ")
	w = whenComma.ReplaceAllString(w, ",")
	w = strings.ReplaceAll(w, " um ", " ")
	w = strings.TrimSuffix(w, " uhr")
	if w == "" {
		return When{}, errors.New("Es fehlt, wann: " + whenForms)
	}
	if m := whenIn.FindStringSubmatch(w); m != nil {
		n, _ := strconv.ParseInt(m[2], 10, 64)
		unit := time.Minute
		switch m[3][0] {
		case 'h', 's':
			unit = time.Hour
		case 'd', 't':
			unit = 24 * time.Hour
		}
		d := time.Duration(n) * unit
		if n < 1 {
			return When{}, errors.New("Dauer ab 1")
		}
		if m[1] == "in" {
			if d > scheduleMaxAhead {
				return When{}, errors.New("Höchstens ein Jahr im Voraus")
			}
			return When{Kind: "once", At: now.Add(d)}, nil
		}
		if d < scheduleMinEvery {
			return When{}, errors.New("Wiederholung: mindestens alle 15 Minuten")
		}
		if d > scheduleMaxEvery {
			return When{}, errors.New("Wiederholung: höchstens alle 31 Tage")
		}
		return When{Kind: "every", Every: d}, nil
	}
	if m := whenISO.FindStringSubmatch(w); m != nil {
		day, err := time.Parse("2006-01-02", m[1])
		if err != nil {
			return When{}, errors.New("Datum nicht verstanden: " + whenForms)
		}
		return onceAt(day.Year(), day.Month(), day.Day(), m[2], now, zone)
	}
	if m := whenDotted.FindStringSubmatch(w); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		if mo < 1 || mo > 12 || d < 1 || d > 31 {
			return When{}, errors.New("Datum nicht verstanden: " + whenForms)
		}
		return onceAt(y, time.Month(mo), d, m[4], now, zone)
	}
	p := strings.Split(w, " ")
	kind := map[string]string{
		"daily": "daily", "täglich": "daily", "weekdays": "weekdays", "werktags": "weekdays",
		"weekly": "weekly", "wöchentlich": "weekly", "monthly": "monthly", "monatlich": "monthly",
	}[p[0]]
	switch {
	case (kind == "daily" || kind == "weekdays") && len(p) == 2:
		h, min, err := clockOf(p[1])
		if err != nil {
			return When{}, err
		}
		return When{Kind: kind, Hour: h, Min: min}, nil
	case kind == "weekly" && len(p) == 3:
		days := 0
		for _, name := range strings.Split(p[1], ",") {
			d, ok := weekdayNames[strings.TrimSuffix(name, ".")]
			if !ok {
				return When{}, errors.New("Wochentage als mo, di, mi, do, fr, sa, so (mehrere mit Komma)")
			}
			days |= dayBit(d)
		}
		h, min, err := clockOf(p[2])
		if err != nil {
			return When{}, err
		}
		return When{Kind: "weekly", Hour: h, Min: min, Days: days}, nil
	case kind == "monthly" && len(p) == 3:
		d := strings.TrimSuffix(p[1], ".")
		day := 0
		switch d {
		case "last", "letzter", "letzten":
		default:
			n, err := strconv.Atoi(d)
			if err != nil || n < 1 || n > 31 || len(d) > 2 {
				return When{}, errors.New("Tag im Monat als 1 bis 31 oder letzter")
			}
			day = n
		}
		h, min, err := clockOf(p[2])
		if err != nil {
			return When{}, err
		}
		return When{Kind: "monthly", Hour: h, Min: min, MonthDay: day}, nil
	}
	return When{}, errors.New("Nicht verstanden, wann: " + whenForms)
}

func hhmm(h, m int) string { return fmt.Sprintf("%02d:%02d", h, m) }

// GermanTime is a moment as the person reads it: "Do 10.12.2026, 07:30"
// (a no-break space keeps the weekday with its date).
func GermanTime(t time.Time, zone *time.Location) string {
	t = t.In(zone)
	return weekShort[(int(t.Weekday())+6)%7] + "\u00a0" + t.Format("02.01.2006, 15:04")
}

// Describe is the rhythm in German: "Täglich um 07:30", "Mo, Mi, Fr um
// 18:00", "Am 24.12.2026 um 18:00", "Alle 2 Stunden", "Monatlich am 1. um
// 08:00".
func (w When) Describe(zone *time.Location) string {
	at := " um " + hhmm(w.Hour, w.Min)
	switch w.Kind {
	case "once":
		return "Am " + w.At.In(zone).Format("02.01.2006") + " um " + w.At.In(zone).Format("15:04")
	case "every":
		min := int(w.Every / time.Minute)
		switch {
		case min == 1440:
			return "Jeden Tag"
		case min%1440 == 0:
			return fmt.Sprintf("Alle %d Tage", min/1440)
		case min == 60:
			return "Jede Stunde"
		case min%60 == 0:
			return fmt.Sprintf("Alle %d Stunden", min/60)
		}
		return fmt.Sprintf("Alle %d Minuten", min)
	case "daily":
		return "Täglich" + at
	case "weekdays":
		return "Werktags" + at
	case "weekly":
		switch w.Days {
		case 0b1111111:
			return "Täglich" + at
		case 0b0011111:
			return "Werktags" + at
		}
		var names []string
		for i := 0; i < 7; i++ {
			if w.Days&(1<<i) != 0 {
				names = append(names, weekShort[i])
			}
		}
		if len(names) == 1 {
			for i := 0; i < 7; i++ {
				if w.Days == 1<<i {
					return "Jeden " + weekLong[i] + at
				}
			}
		}
		return strings.Join(names, ", ") + at
	case "monthly":
		if w.MonthDay == 0 {
			return "Monatlich am letzten Tag" + at
		}
		return fmt.Sprintf("Monatlich am %d.%s", w.MonthDay, at)
	}
	return ""
}

// WhenForm is what the form of the web UI needs to show a schedule again:
// the repetition and its parts (the page builds its texts from it).
type WhenForm struct {
	Repeat   string   `json:"repeat"` // once, every, daily, weekdays, weekly, monthly
	Date     string   `json:"date,omitempty"`
	Time     string   `json:"time,omitempty"`
	Every    int      `json:"every,omitempty"`
	Unit     string   `json:"unit,omitempty"` // m, h
	Days     []string `json:"days,omitempty"` // mo … so
	MonthDay int      `json:"monthDay"`
}

// Form is the parts of w for the web UI.
func (w When) Form(zone *time.Location) WhenForm {
	f := WhenForm{Repeat: w.Kind}
	switch w.Kind {
	case "once":
		t := w.At.In(zone)
		f.Date, f.Time = t.Format("2006-01-02"), t.Format("15:04")
	case "every":
		min := int(w.Every / time.Minute)
		if min%60 == 0 {
			f.Every, f.Unit = min/60, "h"
		} else {
			f.Every, f.Unit = min, "m"
		}
	default:
		f.Time = hhmm(w.Hour, w.Min)
		for i := 0; i < 7; i++ {
			if w.Days&(1<<i) != 0 {
				f.Days = append(f.Days, strings.ToLower(weekShort[i]))
			}
		}
		f.MonthDay = w.MonthDay
	}
	return f
}

// Schedule is one schedule of an account.
type Schedule struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Prompt  string    `json:"prompt"`
	When    string    `json:"when"`
	Skills  []string  `json:"skills"`
	Paused  bool      `json:"paused"`
	Created time.Time `json:"created"`
	// Anchor is where "every" steps from; At the time of "once".
	Anchor  time.Time `json:"anchor"`
	At      time.Time `json:"at,omitzero"`
	Next    time.Time `json:"next"`
	Last    time.Time `json:"last,omitzero"`
	LastRun string    `json:"lastChat,omitempty"`
	Runs    int       `json:"runs"`
	Error   string    `json:"error,omitempty"`
	// Project the runs happen in (a new chat of it each time), "" none.
	Project string `json:"project,omitempty"`
}

// when is the schedule's "when" as parsed at its creation.
func (s Schedule) when(zone *time.Location) (When, error) {
	if !s.At.IsZero() {
		return When{Kind: "once", At: s.At}, nil
	}
	return ParseWhen(s.When, s.Created, zone)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var scheduleID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// ScheduleArgs are the fields of the tool schedule.
type ScheduleArgs struct {
	Action string          `json:"action"`
	ID     string          `json:"id"`
	When   string          `json:"when"`
	Prompt string          `json:"prompt"`
	Title  string          `json:"title"`
	Skills json.RawMessage `json:"skills"`
	// Project: name or id of a project; nil (not sent) means the project
	// of the chat the tool is called in, "" none.
	Project *string `json:"project"`
}

// skillNames reads "skills" as a list or a comma separated string.
func (a ScheduleArgs) skillNames() []string {
	var list []string
	if json.Unmarshal(a.Skills, &list) == nil {
		return list
	}
	var s string
	if json.Unmarshal(a.Skills, &s) == nil {
		for _, n := range strings.Split(s, ",") {
			if strings.TrimSpace(n) != "" {
				list = append(list, strings.TrimSpace(n))
			}
		}
	}
	return list
}

// NewSchedule checks the fields and makes a schedule; exists tells
// whether a skill of that name exists, project the id of the project
// a.Project names ("" none).
func NewSchedule(a ScheduleArgs, count int, exists func(string) bool, project string, now time.Time, zone *time.Location) (Schedule, error) {
	if count >= ScheduleMax {
		return Schedule{}, fmt.Errorf("Höchstens %d Zeitpläne", ScheduleMax)
	}
	s := Schedule{ID: newID(), Created: now}
	if err := s.set(a, exists, project, now, zone); err != nil {
		return Schedule{}, err
	}
	return s, nil
}

// set puts the fields of a into s (a new schedule or the person's change);
// runs so far stay, the rhythm starts anew at now.
func (s *Schedule) set(a ScheduleArgs, exists func(string) bool, project string, now time.Time, zone *time.Location) error {
	prompt, title := strings.TrimSpace(a.Prompt), strings.TrimSpace(a.Title)
	if prompt == "" {
		return errors.New("Es fehlt, was Kyce dann tun soll")
	}
	if runes(prompt) > schedulePrompt {
		return errors.New("Der Auftrag ist zu lang (höchstens 4000 Zeichen)")
	}
	if title == "" {
		title = cut(spaces.ReplaceAllString(prompt, " "), 60)
	}
	title = cut(spaces.ReplaceAllString(title, " "), 80)
	w, err := ParseWhen(a.When, now, zone)
	if err != nil {
		return err
	}
	skills := []string{}
	for _, n := range a.skillNames() {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if !exists(n) {
			return fmt.Errorf("Kein Skill „%s“", cut(n, 60))
		}
		if !contains(skills, n) {
			skills = append(skills, n)
		}
	}
	if len(skills) > scheduleSkills {
		return errors.New("Höchstens 5 Skills je Zeitplan")
	}
	s.Title, s.Prompt, s.When, s.Skills, s.Project = title, prompt, strings.TrimSpace(a.When), skills, project
	s.Anchor, s.Next, s.At, s.Error = now, w.Next(now, now, zone), time.Time{}, ""
	if w.Once() {
		// Kept: a relative time ("in 2h") is not parsed again later.
		s.At = w.At
	}
	return nil
}

// SetPaused pauses or resumes; a one-time schedule whose time passed while
// it was paused runs right away.
func (s *Schedule) SetPaused(paused bool, now time.Time, zone *time.Location) error {
	s.Paused = paused
	if paused {
		return nil
	}
	w, err := s.when(zone)
	if err != nil {
		return err
	}
	if w.Once() {
		s.Next = w.At
		if s.Next.Before(now.Add(5 * time.Second)) {
			s.Next = now.Add(5 * time.Second)
		}
	} else {
		s.Next = w.Next(s.Anchor, now, zone)
	}
	s.Error = ""
	return nil
}

// Fired notes a run at now (manual: "Jetzt ausführen", the plan stays) and
// tells whether the schedule is used up (a one-time one after its run).
func (s *Schedule) Fired(chat string, manual bool, now time.Time, zone *time.Location) (gone bool) {
	s.Last, s.Runs = now, s.Runs+1
	if chat != "" {
		s.LastRun = chat
	}
	if manual {
		return false
	}
	w, err := s.when(zone)
	if err != nil || w.Once() {
		return true
	}
	s.Next = w.Next(s.Anchor, now.Add(30*time.Second), zone)
	return false
}

// Rhythm is the parsed "when" of the schedule (a one-time one by its
// time), ok false when it no longer parses.
func (s Schedule) Rhythm(zone *time.Location) (When, bool) {
	w, err := s.when(zone)
	return w, err == nil
}

// Label is the rhythm in German ("Täglich um 07:30"); the stored text when
// it no longer parses.
func (s Schedule) Label(zone *time.Location) string {
	if w, ok := s.Rhythm(zone); ok {
		return w.Describe(zone)
	}
	return s.When
}

// Line is the schedule in one line for the model; projectName names the
// project of the schedule.
func (s Schedule) Line(zone *time.Location, projectName string) string {
	b := s.ID + " · „" + s.Title + "“ · " + s.Label(zone)
	if s.Project != "" {
		if projectName == "" {
			projectName = "?"
		}
		b += " · Projekt „" + projectName + "“"
	}
	if s.Paused {
		b += " · pausiert"
	} else {
		b += " · nächster Lauf " + GermanTime(s.Next, zone)
	}
	if len(s.Skills) > 0 {
		b += " · Skills " + strings.Join(s.Skills, ", ")
	}
	if s.Error != "" {
		b += " · zuletzt übersprungen: " + cut(s.Error, 100)
	}
	return b
}

// ValidScheduleID tells whether s can be the id of a schedule.
func ValidScheduleID(s string) bool { return scheduleID.MatchString(s) }

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
