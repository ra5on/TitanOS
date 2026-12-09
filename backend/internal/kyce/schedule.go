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

// When is a parsed "when": once at a time, every n, daily, on weekdays or
// weekly at a local time.
type When struct {
	Kind  string // once, every, daily, weekdays, weekly
	At    time.Time
	Every time.Duration
	Hour  int
	Min   int
	Day   time.Weekday
}

// Once tells whether the schedule runs one time only.
func (w When) Once() bool { return w.Kind == "once" }

// Next is the next run strictly after now; for "once" the time itself.
// "every" steps from anchor; the clock kinds keep the local time across
// daylight saving changes.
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
	for i := 0; i < 9; i++ {
		d := after.AddDate(0, 0, i)
		t := time.Date(d.Year(), d.Month(), d.Day(), w.Hour, w.Min, 0, 0, zone)
		if !t.After(after) {
			continue
		}
		wd := t.Weekday()
		if w.Kind == "weekdays" && (wd == time.Saturday || wd == time.Sunday) {
			continue
		}
		if w.Kind == "weekly" && wd != w.Day {
			continue
		}
		return t
	}
	return now.Add(24 * time.Hour)
}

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

var (
	whenIn    = regexp.MustCompile(`^(in|every) (\d{1,6}) ?(m|min|h|d)$`)
	whenClock = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	whenISO   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}t\d{2}:\d{2}(:\d{2})?$`)
	spaces    = regexp.MustCompile(`\s+`)
)

const whenForms = "„in 30m“, „every 2h“ (mindestens 15 min), „daily 07:30“, „weekdays 07:30“, „weekly mo 07:30“ oder „2026-12-24T18:00“"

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

// ParseWhen parses "when" at now; errors in German name the allowed forms.
func ParseWhen(raw string, now time.Time, zone *time.Location) (When, error) {
	w := spaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), " ")
	if w == "" {
		return When{}, errors.New("when fehlt: " + whenForms)
	}
	if m := whenIn.FindStringSubmatch(w); m != nil {
		n, _ := strconv.ParseInt(m[2], 10, 64)
		unit := time.Minute
		switch m[3] {
		case "h":
			unit = time.Hour
		case "d":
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
			return When{}, errors.New("every: mindestens 15 Minuten")
		}
		if d > scheduleMaxEvery {
			return When{}, errors.New("every: höchstens 31 Tage")
		}
		return When{Kind: "every", Every: d}, nil
	}
	p := strings.Split(w, " ")
	switch {
	case (p[0] == "daily" || p[0] == "weekdays") && len(p) == 2:
		h, min, err := clockOf(p[1])
		if err != nil {
			return When{}, err
		}
		return When{Kind: p[0], Hour: h, Min: min}, nil
	case p[0] == "weekly" && len(p) == 3:
		d, ok := weekdayNames[p[1]]
		if !ok {
			return When{}, errors.New("Wochentag als mo, di, mi, do, fr, sa oder so")
		}
		h, min, err := clockOf(p[2])
		if err != nil {
			return When{}, err
		}
		return When{Kind: "weekly", Hour: h, Min: min, Day: d}, nil
	}
	if whenISO.MatchString(w) {
		layout := "2006-01-02t15:04"
		if len(w) > 16 {
			layout = "2006-01-02t15:04:05"
		}
		at, err := time.ParseInLocation(layout, w, zone)
		if err != nil {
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
	return When{}, errors.New("when nicht verstanden: " + whenForms)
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
// whether a skill of that name exists.
func NewSchedule(a ScheduleArgs, count int, exists func(string) bool, now time.Time, zone *time.Location) (Schedule, error) {
	prompt, title := strings.TrimSpace(a.Prompt), strings.TrimSpace(a.Title)
	if prompt == "" {
		return Schedule{}, errors.New("prompt fehlt: was Kyce dann tun soll")
	}
	if runes(prompt) > schedulePrompt {
		return Schedule{}, errors.New("prompt: höchstens 4000 Zeichen")
	}
	if title == "" {
		title = cut(spaces.ReplaceAllString(prompt, " "), 60)
	}
	title = cut(spaces.ReplaceAllString(title, " "), 80)
	w, err := ParseWhen(a.When, now, zone)
	if err != nil {
		return Schedule{}, err
	}
	var skills []string
	for _, n := range a.skillNames() {
		n = strings.TrimSpace(n)
		if !exists(n) {
			return Schedule{}, fmt.Errorf("Kein Skill „%s“", cut(n, 60))
		}
		if !contains(skills, n) {
			skills = append(skills, n)
		}
	}
	if len(skills) > scheduleSkills {
		return Schedule{}, errors.New("Höchstens 5 Skills je Zeitplan")
	}
	if count >= ScheduleMax {
		return Schedule{}, fmt.Errorf("Höchstens %d Zeitpläne", ScheduleMax)
	}
	s := Schedule{ID: newID(), Title: title, Prompt: prompt, When: strings.TrimSpace(a.When), Skills: skills, Created: now, Anchor: now, Next: w.Next(now, now, zone)}
	if s.Skills == nil {
		s.Skills = []string{}
	}
	if w.Once() {
		s.At = w.At
	}
	return s, nil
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

// Line is the schedule in one line for the model.
func (s Schedule) Line(zone *time.Location) string {
	b := s.ID + " · „" + s.Title + "“ · " + s.When
	if s.Paused {
		b += " · pausiert"
	} else {
		b += " · nächster Lauf " + s.Next.In(zone).Format("2006-01-02 15:04")
	}
	if len(s.Skills) > 0 {
		b += " · Skills [" + strings.Join(s.Skills, ", ") + "]"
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
