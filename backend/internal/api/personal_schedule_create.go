package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// personalScheduleDailyMax is the default of the schedules the Agent may
// create per account and day; settings.limits.schedules changes it (1.83,
// AP K.3: 1–personalScheduleDayMax).
const (
	personalScheduleDailyMax = 10
	personalScheduleDayMax   = 50
)

var errPersonalScheduleQuota error = personalModelText("Tageslimit neuer Zeitpläne durch den Agenten erreicht (Einstellungen › Persönliche Rechte › Limits; day limit of new schedules reached)")

// personalScheduleLimitOf is the day limit of schedules the Agent creates.
func personalScheduleLimitOf(v pa.Settings) int {
	if v.Limits != nil && v.Limits.Schedules >= 1 && v.Limits.Schedules <= personalScheduleDayMax {
		return v.Limits.Schedules
	}
	return personalScheduleDailyMax
}

type personalScheduleQuota struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

func init() {
	registerPersonalTools(func(s *Server) []personalTool {
		return []personalTool{
			{ID: personalScheduleRemind, Title: "Erinnerung mit Uhrzeit anlegen", App: "agent", Class: pa.ClassOwnLow,
				Default: pa.Auto, Preferred: pa.Auto, Prepare: s.personalPrepareSchedule,
				Apply: s.personalApplySchedule, Check: s.personalCheckSchedule},
			{ID: personalScheduleAgent, Title: "Geplanten Agent-Auftrag anlegen", App: "agent", Class: pa.ClassOwnChange,
				Default: pa.Ask, Preferred: pa.Ask, Prepare: s.personalPrepareSchedule,
				Apply: s.personalApplySchedule, Check: s.personalCheckSchedule,
				MustApprove: func(pa.Preview) bool { return true }},
		}
	})
}

func personalScheduleShape(u auth.User, kinds []string) map[string]any {
	short := func(n int) map[string]any { return map[string]any{"type": "string", "maxLength": n} }
	arr := func(items map[string]any, max int) map[string]any {
		return map[string]any{"type": "array", "items": items, "minItems": 1, "maxItems": max}
	}
	props := map[string]any{
		"kind":   map[string]any{"type": "string", "enum": kinds},
		"title":  short(personalTaskTitle),
		"text":   short(300),
		"prompt": short(personalTaskPrompt),
		"when":   short(16),
		"cron":   short(100),
		"repeat": schema(map[string]any{
			"every":    map[string]any{"type": "string", "enum": []string{"day", "weekday", "week", "month", "year", "hours"}},
			"times":    arr(short(5), personalTaskTimes),
			"days":     arr(map[string]any{"type": "integer", "minimum": 0, "maximum": 6}, 7),
			"interval": map[string]any{"type": "integer", "minimum": 1, "maximum": 365},
			"start":    short(10), "until": short(10),
		}, "every", "times"),
	}
	if u.Role.CanAdminister() {
		props["on_event"] = arr(short(30), len(personalEventGroups))
	}
	return schema(props, "kind", "title")
}

func personalScheduleCreateModel(u auth.User, kinds []string) *personalModelTool {
	desc := `Erinnerung oder Auftrag planen. Ortszeit; genau eines aus when/repeat/cron. Beispiel: {"kind":"remind","title":"Backups","text":"Backups einrichten","when":"2026-12-03T20:25"}`
	cap := personalScheduleRemind
	if len(kinds) == 1 && kinds[0] == "agent" {
		cap = personalScheduleAgent
		desc = `Auftrag mit Freigabe planen. Beispiel: {"kind":"agent","title":"Postfach","prompt":"Fasse Absender zusammen","repeat":{"every":"day","times":["08:00"]}}`
	}
	if u.Role.CanAdminister() {
		desc = strings.Replace(desc, " Beispiel:", " Auch on_event. Beispiel:", 1)
	}
	return &personalModelTool{Name: "schedule_create", Cap: cap, Area: "schedules", Change: true,
		Description: desc, Params: personalScheduleShape(u, kinds)}
}

// personalScheduleRef is the moment a schedule was proposed (personalCall
// Ref, 1.83 Fehler 1): "today" and the first run are read against it, so
// that an approval given days later finds the very same schedule. Without
// a usable mark – older jobs, a mark in the future or older than 30 days –
// it is now.
func personalScheduleRef(ref string, now time.Time) time.Time {
	t, err := time.Parse(time.RFC3339, ref)
	if err != nil || t.After(now.Add(time.Minute)) || now.Sub(t) > 30*24*time.Hour {
		return now
	}
	return t
}

// personalParseScheduleRequest reads a proposed schedule against the moment
// of the proposal; next is its first run seen from then.
func personalParseScheduleRequest(u auth.User, r pa.Request, now time.Time, zone *time.Location) (in personalTaskInput, next, ref time.Time, err error) {
	var wrapper personalCall
	if err := toolcatalog.DecodeArgs(r.Args, &wrapper); err != nil {
		return in, next, now, err
	}
	if wrapper.Tool != "schedule_create" {
		return in, next, now, errPersonalInvalid
	}
	var raw personalScheduleInput
	if err := toolcatalog.DecodeArgs(wrapper.Args, &raw); err != nil {
		return in, next, now, err
	}
	if r.Tool != personalScheduleCap(raw.Kind) {
		return in, next, now, errPersonalDenied
	}
	ref = personalScheduleRef(wrapper.Ref, now)
	in, next, err = raw.task(u, ref, zone)
	return in, next, ref, err
}

// personalScheduleRequest reads a proposed schedule: schedule_create, or
// (1.83, AP H.5) schedule_from_template, which is a schedule_create of kind
// agent made from a template (with its limits and the template's id).
func (s *Server) personalScheduleRequest(u auth.User, r pa.Request, now time.Time, zone *time.Location) (in personalTaskInput, next, ref time.Time, err error) {
	var wrapper personalCall
	if err := toolcatalog.DecodeArgs(r.Args, &wrapper); err != nil {
		return in, next, now, err
	}
	if wrapper.Tool != "schedule_from_template" {
		return personalParseScheduleRequest(u, r, now, zone)
	}
	if r.Tool != personalScheduleAgent {
		return in, next, now, errPersonalDenied
	}
	ref = personalScheduleRef(wrapper.Ref, now)
	in, next, err = s.personalScheduleFromTemplate(u, wrapper.Args, personalEnglishOf(r.Prompt), ref, zone)
	return in, next, ref, err
}

// personalScheduleNextNow is the first run of a schedule from now on;
// errPersonalTimePassed when a one-time schedule's moment went by.
func personalScheduleNextNow(in personalTaskInput, now time.Time, zone *time.Location) (time.Time, error) {
	if in.Repeat.Kind == "event" {
		return time.Time{}, nil
	}
	next := personalTaskNext(pa.Task{Repeat: in.Repeat, On: in.On}, now, zone)
	if next.IsZero() {
		return next, errPersonalTimePassed
	}
	return next, nil
}

func (s *Server) personalCheckSchedule(_ context.Context, u auth.User, r pa.Request) error {
	_, _, _, err := s.personalScheduleRequest(s.personalFresh(u), r, s.personalNow(), s.personalZone())
	return err
}

type personalSchedulePreview struct {
	Kind  string            `json:"kind"`
	Input personalTaskInput `json:"input"`
	Next  time.Time         `json:"next,omitzero"`
	// Ref is the moment the schedule was read against (1.83).
	Ref time.Time `json:"ref,omitzero"`
}

var (
	personalWeekdaysDE = []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	personalWeekdaysEN = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

// personalScheduleNextText: "nächster Lauf: Fr 04.12.2026 08:00
// (Europe/Berlin)", in English "next run: Fri 12/04/2026 08:00 (…)".
func personalScheduleNextText(next time.Time, zone *time.Location, english bool) string {
	if next.IsZero() {
		return pick(english, "bei gewählten NAS-Meldungen", "on chosen NAS messages")
	}
	local := next.In(zone)
	if english {
		return fmt.Sprintf("next run: %s %s (%s)", personalWeekdaysEN[local.Weekday()], local.Format("01/02/2006 15:04"), zone.String())
	}
	return fmt.Sprintf("nächster Lauf: %s %s (%s)", personalWeekdaysDE[local.Weekday()], local.Format("02.01.2006 15:04"), zone.String())
}

func (s *Server) personalPrepareSchedule(_ context.Context, u auth.User, r pa.Request) (pa.Preview, error) {
	zone, now := s.personalZone(), s.personalNow()
	in, next, ref, err := s.personalScheduleRequest(s.personalFresh(u), r, now, zone)
	if err != nil {
		return pa.Preview{}, err
	}
	// The preview stays the same while the approval waits; only a moment
	// that has gone by meanwhile ends it (Fehler 1).
	if _, err := personalScheduleNextNow(in, now, zone); err != nil {
		return pa.Preview{}, err
	}
	data, err := json.Marshal(personalSchedulePreview{Kind: in.taskAction(), Input: in, Next: next.UTC(), Ref: ref.UTC()})
	if err != nil {
		return pa.Preview{}, err
	}
	desc := in.Prompt
	if in.taskAction() == personalRemindAction {
		desc = in.taskText()
	}
	details := in.Title + " · " + personalScheduleNextText(next, zone, personalEnglishOf(r.Prompt)) + "\n" + desc
	if len(in.On) > 0 {
		details += "\nNAS-Meldungen: " + strings.Join(in.On, ", ")
	} else {
		details += "\nZeitplan: " + personalScheduleRuleText(in.Repeat)
	}
	return pa.Preview{Title: s.personal.tools[r.Tool].Title, Text: details, Data: data}, nil
}

func personalScheduleRuleText(r pa.Repeat) string {
	var rule string
	switch r.Kind {
	case "once":
		rule = "einmalig"
	case "days":
		if r.Every == 1 {
			rule = "täglich"
		} else {
			rule = fmt.Sprintf("alle %d Tage", r.Every)
		}
	case "weekdays":
		names := []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
		var ds []string
		for _, d := range r.Days {
			ds = append(ds, names[d])
		}
		rule = strings.Join(ds, ", ")
	case "monthly":
		rule = fmt.Sprintf("alle %d Monate", r.Every)
	case "yearly":
		rule = "jährlich"
	case "hours":
		rule = fmt.Sprintf("alle %d Stunden", r.Every)
	}
	rule += " · " + strings.Join(r.Times, ", ") + " · Start " + r.Start
	if r.EndDate != "" {
		rule += " · bis " + r.EndDate
	}
	return rule
}

func personalScheduleIdentity(in personalTaskInput) string {
	return personalDigest([]any{in.taskAction(), in.Title, in.Prompt, in.taskText(), in.Repeat, in.On})
}

func (s *Server) personalApplySchedule(ctx context.Context, u auth.User, r pa.Request, preview pa.Preview) (pa.Result, error) {
	if err := ctx.Err(); err != nil {
		return pa.Result{}, err
	}
	now, zone := s.personalNow(), s.personalZone()
	fresh := s.personalFresh(u)
	in, _, _, err := s.personalScheduleRequest(fresh, r, now, zone)
	if err != nil {
		return pa.Result{}, err
	}
	var approved personalSchedulePreview
	if json.Unmarshal(preview.Data, &approved) != nil || approved.Kind != in.taskAction() ||
		personalScheduleIdentity(approved.Input) != personalScheduleIdentity(in) {
		// Only a change of the content is a conflict: the schedule is read
		// against the moment of the proposal, so a later approval (past
		// midnight, days later) finds the same one (1.83, Fehler 1).
		return pa.Result{}, errPersonalConflict
	}
	next, err := personalScheduleNextNow(in, now, zone)
	if err != nil {
		return pa.Result{}, errors.Join(pa.ErrNoEffect, err)
	}
	var task pa.Task
	status := "angelegt"
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if a.Settings.Paused || personalCap(s.personal.tools[r.Tool], a, fresh).Effective == pa.Never {
			return errPersonalDenied
		}
		if in.Repeat.Kind == "event" && !s.personalFresh(fresh).Role.CanAdminister() {
			return errPersonalDenied
		}
		key := personalScheduleIdentity(in)
		for _, t := range a.Tasks {
			action := t.Action
			if action == "" {
				action = "agent"
			}
			old := personalTaskInput{Action: &action, Title: t.Title, Prompt: t.Prompt, Text: &t.Text, Repeat: t.Repeat, On: t.On}
			if personalScheduleIdentity(old) == key {
				task, status = t, "schon angelegt"
				return nil
			}
		}
		if len(a.Tasks) >= personalTasksMax {
			return errPersonalFull
		}
		day := now.In(zone).Format(time.DateOnly)
		if a.ScheduleQuota.Day != day {
			a.ScheduleQuota = personalScheduleQuota{Day: day}
		}
		if a.ScheduleQuota.Count >= personalScheduleLimitOf(a.Settings) {
			return errPersonalScheduleQuota
		}
		task = pa.Task{ID: personalID(), Title: in.Title, Prompt: in.Prompt, Repeat: in.Repeat, On: in.On,
			Action: in.taskAction(), Text: in.taskText(), Created: now.UTC(), Next: next.UTC(), CreatedBy: "agent",
			// 1.83 (AP H.5): from a template, its limits and id.
			Limits: personalTaskLimitsOrNil(in.Limits), Template: in.Template}
		a.Tasks = append(a.Tasks, task)
		a.ScheduleQuota.Count++
		if a.TaskOrigins == nil {
			a.TaskOrigins = map[string]string{}
		}
		a.TaskOrigins[task.ID] = r.Origin
		return nil
	})
	if err != nil {
		for _, noEffect := range []error{errPersonalDenied, errPersonalFull, errPersonalScheduleQuota, context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, noEffect) {
				return pa.Result{}, errors.Join(pa.ErrNoEffect, err)
			}
		}
		return pa.Result{}, err // a storage error may be after the durable write
	}
	data, err := json.Marshal(task)
	return pa.Result{Title: task.Title, Text: status + " · " + personalScheduleNextText(task.Next, zone, personalEnglishOf(r.Prompt)),
		Link: "/agent?task=" + url.QueryEscape(task.ID), Data: data}, err
}
