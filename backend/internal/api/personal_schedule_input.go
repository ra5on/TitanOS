package api

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

const (
	personalScheduleRemind = "schedule.remind"
	personalScheduleAgent  = "schedule.create"
)

var (
	errPersonalScheduleShape = errors.New("genau eine Zeit angeben: when (YYYY-MM-DDTHH:MM), repeat, on_event oder cron")
	errPersonalScheduleCron  = errors.New("dieses Cron-Muster wird nicht unterstützt; nutze repeat")
	errPersonalScheduleGap   = errors.New("Agent-Aufträge brauchen mindestens 15 Minuten zwischen zwei Läufen")
)

type personalScheduleRepeat struct {
	Every    string   `json:"every"`
	Times    []string `json:"times"`
	Days     []int    `json:"days,omitempty"`
	Interval int      `json:"interval,omitempty"`
	Start    string   `json:"start,omitempty"`
	Until    string   `json:"until,omitempty"`
}

type personalScheduleInput struct {
	Kind    string                  `json:"kind"`
	Title   string                  `json:"title"`
	Text    string                  `json:"text,omitempty"`
	Prompt  string                  `json:"prompt,omitempty"`
	When    string                  `json:"when,omitempty"`
	Repeat  *personalScheduleRepeat `json:"repeat,omitempty"`
	OnEvent []string                `json:"on_event,omitempty"`
	Cron    string                  `json:"cron,omitempty"`
}

var personalScheduleWhen = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}$`)

func personalScheduleCap(kind string) string {
	switch kind {
	case personalRemindAction:
		return personalScheduleRemind
	case "agent":
		return personalScheduleAgent
	}
	return ""
}

func (in personalScheduleInput) task(u auth.User, now time.Time, zone *time.Location) (personalTaskInput, time.Time, error) {
	out := personalTaskInput{Title: in.Title, Prompt: in.Prompt, Action: &in.Kind}
	var next time.Time
	switch in.Kind {
	case personalRemindAction:
		if in.Prompt != "" {
			return out, next, errPersonalInvalid
		}
		out.Text = &in.Text
	case "agent":
		if in.Text != "" {
			return out, next, errPersonalInvalid
		}
	default:
		return out, next, errPersonalInvalid
	}
	options := 0
	for _, present := range []bool{in.When != "", in.Repeat != nil, in.OnEvent != nil, in.Cron != ""} {
		if present {
			options++
		}
	}
	if options != 1 {
		return out, next, errPersonalScheduleShape
	}
	local := now.In(zone)
	today := local.Format(time.DateOnly)
	switch {
	case in.When != "":
		if !personalScheduleWhen.MatchString(in.When) {
			return out, next, errPersonalScheduleShape
		}
		out.Repeat = pa.Repeat{Kind: "once", Start: in.When[:10], Times: []string{in.When[11:]}}
	case in.Repeat != nil:
		r, err := personalScheduleRepeatRule(*in.Repeat, today)
		if err != nil {
			return out, next, err
		}
		out.Repeat = r
	case in.OnEvent != nil:
		if in.Kind != "agent" || !u.Role.CanAdminister() {
			return out, next, errPersonalDenied
		}
		out.Repeat = pa.Repeat{Kind: "event"}
		out.On = slices.Clone(in.OnEvent)
	case in.Cron != "":
		r, err := personalParseScheduleCron(in.Cron, local)
		if err != nil {
			return out, next, err
		}
		out.Repeat = r
	}
	if err := out.check(); err != nil {
		return out, next, err
	}
	if out.Repeat.Kind == "event" {
		out.Repeat.Start = today
		return out, next, nil
	}
	if in.Kind == "agent" && !personalScheduleAgentSpacing(out.Repeat.Times) {
		return out, next, errPersonalScheduleGap
	}
	next = personalTaskNext(pa.Task{Repeat: out.Repeat}, now, zone)
	if next.IsZero() {
		return out, next, errPersonalTaskPast
	}
	return out, next, nil
}

func personalScheduleRepeatRule(in personalScheduleRepeat, today string) (pa.Repeat, error) {
	r := pa.Repeat{Every: in.Interval, Times: slices.Clone(in.Times), Days: slices.Clone(in.Days), Start: in.Start}
	if r.Every == 0 {
		r.Every = 1
	}
	if r.Every < 1 || r.Every > 365 {
		return r, errPersonalInvalid
	}
	if r.Start == "" {
		r.Start = today
	}
	if in.Until != "" {
		r.End, r.EndDate = "date", in.Until
	}
	switch in.Every {
	case "day":
		r.Kind = "days"
	case "weekday":
		r.Kind = "weekdays"
		if len(r.Days) == 0 {
			r.Days = []int{1, 2, 3, 4, 5}
		}
	case "week":
		r.Kind = "weekdays"
		if len(r.Days) == 0 {
			start, err := time.Parse(time.DateOnly, r.Start)
			if err != nil {
				return r, errPersonalInvalid
			}
			r.Days = []int{int(start.Weekday())}
		}
	case "month":
		r.Kind = "monthly"
	case "year":
		r.Kind = "yearly"
	case "hours":
		r.Kind = "hours"
		if len(r.Times) != 1 {
			return r, errPersonalInvalid
		}
	default:
		return r, errPersonalInvalid
	}
	if (r.Kind == "weekdays" || r.Kind == "yearly") && r.Every != 1 ||
		r.Kind != "weekdays" && len(r.Days) != 0 {
		return r, errPersonalInvalid
	}
	return r, nil
}

func personalScheduleAgentSpacing(times []string) bool {
	last, first := -1, -1
	for _, clock := range times {
		h, _ := strconv.Atoi(clock[:2])
		m, _ := strconv.Atoi(clock[3:])
		value := 60*h + m
		if last >= 0 && value-last < 15 {
			return false
		}
		if first < 0 {
			first = value
		}
		last = value
	}
	return first < 0 || first+24*60-last >= 15
}

func personalCronNumber(s string, low, high int) (int, bool) {
	if len(s) == 0 || len(s) > 2 || strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= low && n <= high
}

// Only accept forms that map directly to Repeat. No slash ranges, names,
// timezone overrides or implicit day-of-month/weekday unions.
func personalParseScheduleCron(value string, local time.Time) (pa.Repeat, error) {
	parts := strings.Fields(value)
	r := pa.Repeat{Start: local.Format(time.DateOnly), Every: 1}
	if len(parts) != 5 || parts[3] != "*" {
		return r, errPersonalScheduleCron
	}
	minute, ok := personalCronNumber(parts[0], 0, 59)
	if !ok {
		return r, errPersonalScheduleCron
	}
	if step, interval := strings.CutPrefix(parts[1], "*/"); interval {
		n, ok := personalCronNumber(step, 1, 23)
		if !ok || 24%n != 0 || parts[2] != "*" || parts[4] != "*" {
			return r, errPersonalScheduleCron
		}
		r.Kind, r.Every, r.Times = "hours", n, []string{fmt.Sprintf("00:%02d", minute)}
		return r, nil
	}
	if parts[1] == "*" && parts[2] == "*" && parts[4] == "*" {
		r.Kind, r.Times = "hours", []string{fmt.Sprintf("00:%02d", minute)}
		return r, nil
	}
	hour, ok := personalCronNumber(parts[1], 0, 23)
	if !ok {
		return r, errPersonalScheduleCron
	}
	r.Times = []string{fmt.Sprintf("%02d:%02d", hour, minute)}
	if parts[2] == "*" && parts[4] == "*" {
		r.Kind = "days"
		return r, nil
	}
	if parts[2] == "*" {
		r.Kind = "weekdays"
		for _, raw := range strings.Split(parts[4], ",") {
			n, ok := personalCronNumber(raw, 0, 7)
			if !ok || len(r.Days) == 7 {
				return r, errPersonalScheduleCron
			}
			r.Days = append(r.Days, n%7)
		}
		return r, nil
	}
	// Cron skips missing month days while Repeat clamps them; do not
	// silently change semantics for the 29th to 31st.
	if day, ok := personalCronNumber(parts[2], 1, 28); ok && parts[4] == "*" {
		start := time.Date(local.Year(), local.Month(), day, 0, 0, 0, 0, local.Location())
		if day < local.Day() {
			start = start.AddDate(0, 1, 0)
		}
		r.Kind, r.Start = "monthly", start.Format(time.DateOnly)
		return r, nil
	}
	return r, errPersonalScheduleCron
}
