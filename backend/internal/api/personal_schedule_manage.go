package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

const (
	personalScheduleList   = "schedule.list"
	personalScheduleUpdate = "schedule.update"
	personalScheduleDelete = "schedule.delete"
	personalScheduleRun    = "schedule.run"
)

var personalScheduleManageNames = map[string]string{
	"schedule_list":   personalScheduleList,
	"schedule_update": personalScheduleUpdate,
	"schedule_delete": personalScheduleDelete,
	"schedule_run":    personalScheduleRun,
}

func init() {
	registerPersonalTools(func(s *Server) []personalTool {
		return []personalTool{
			{ID: personalScheduleList, Title: "Eigene Zeitpläne ansehen", App: "agent", Class: pa.ClassRead,
				Default: pa.Auto, Preferred: pa.Auto, Prepare: s.personalPrepareScheduleList},
			{ID: personalScheduleUpdate, Title: "Eigenen Zeitplan ändern", App: "agent", Class: pa.ClassOwnChange,
				Default: pa.Auto, Preferred: pa.Auto, Check: personalCheckScheduleMutation,
				Prepare: s.personalPrepareScheduleMutation, Apply: s.personalApplyScheduleMutation,
				MustApprove: func(p pa.Preview) bool {
					var plan personalScheduleMutation
					return json.Unmarshal(p.Data, &plan) != nil || plan.Kind == "agent"
				}},
			{ID: personalScheduleDelete, Title: "Eigenen Zeitplan löschen", App: "agent", Class: pa.ClassCritical,
				Default: pa.Ask, Preferred: pa.Ask, Sensitive: true, Check: personalCheckScheduleMutation,
				Prepare: s.personalPrepareScheduleMutation, Apply: s.personalApplyScheduleMutation},
			{ID: personalScheduleRun, Title: "Eigenen Zeitplan jetzt ausführen", App: "agent", Class: pa.ClassOwnChange,
				Default: pa.Ask, Preferred: pa.Ask, Check: personalCheckScheduleMutation,
				Prepare: s.personalPrepareScheduleMutation, Apply: s.personalApplyScheduleMutation,
				MustApprove: func(pa.Preview) bool { return true }},
		}
	})
}

func (s *Server) personalScheduleManageModel(u auth.User) []*personalModelTool {
	list := &personalModelTool{Name: "schedule_list", Cap: personalScheduleList, Area: "schedules",
		Description: "Eigene Zeitpläne mit Typ, ID, Status und Fälligkeit. Beispiel: {}",
		Params:      schema(nil), read: func(ctx context.Context, u auth.User, args json.RawMessage) (string, error) {
			p, err := s.personalPrepareScheduleList(ctx, u, pa.Request{Tool: personalScheduleList,
				Args: json.RawMessage(`{"tool":"schedule_list","args":{}}`)})
			return p.Text, err
		}}
	ids := map[string]any{"id": map[string]any{"type": "string", "minLength": 1, "maxLength": 96}}
	update := personalScheduleShape(u, []string{"agent", personalRemindAction})["properties"].(map[string]any)
	delete(update, "kind")
	update["id"] = ids["id"]
	update["paused"] = map[string]any{"type": "boolean"}
	return []*personalModelTool{list,
		{Name: "schedule_update", Cap: personalScheduleUpdate, Area: "schedules", Change: true,
			Description: `Eigenen Zeitplan ändern (nur genannte Felder). ID aus schedule_list. Beispiel: {"id":"abc","paused":true}`,
			Params:      schema(update, "id")},
		{Name: "schedule_delete", Cap: personalScheduleDelete, Area: "schedules", Change: true,
			Description: `Eigenen Zeitplan nach Freigabe löschen. ID aus schedule_list. Beispiel: {"id":"abc"}`,
			Params:      schema(ids, "id")},
		{Name: "schedule_run", Cap: personalScheduleRun, Area: "schedules", Change: true,
			Description: `Eigenen Zeitplan einmal jetzt ausführen (Freigabe), ohne Wiederholung zu verschieben. ID aus schedule_list. Beispiel: {"id":"abc"}`,
			Params:      schema(ids, "id")},
	}
}

func personalScheduledKind(t pa.Task) string {
	if t.Action == "" {
		return "agent"
	}
	return t.Action
}

func (s *Server) personalPrepareScheduleList(_ context.Context, u auth.User, r pa.Request) (pa.Preview, error) {
	var call personalCall
	if err := toolcatalog.DecodeArgs(r.Args, &call); err != nil {
		return pa.Preview{}, err
	}
	if call.Tool != "schedule_list" || toolcatalog.DecodeArgs(call.Args, &struct{}{}) != nil {
		return pa.Preview{}, errPersonalInvalid
	}
	type row struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Kind   string `json:"kind"`
		Next   string `json:"next,omitempty"`
		Paused bool   `json:"paused,omitempty"`
	}
	rows := []row{}
	zone := s.personalZone()
	err := s.personalTxn(u, false, func(a *personalAccount) error {
		if personalCap(s.personal.tools[r.Tool], a, s.personalFresh(u)).Effective == pa.Never {
			return errPersonalDenied
		}
		for _, t := range a.Tasks {
			item := row{ID: t.ID, Title: t.Title, Kind: personalScheduledKind(t), Paused: t.Paused}
			if due := personalScheduledDue(t); !due.IsZero() {
				item.Next = due.In(zone).Format(time.RFC3339)
			}
			rows = append(rows, item)
		}
		return nil
	})
	data, encErr := json.Marshal(rows)
	return pa.Preview{Title: "Eigene Zeitpläne", Text: string(data), Read: "private", ReadOwn: true}, errors.Join(err, encErr)
}

type personalScheduleChangeInput struct {
	ID      string                  `json:"id"`
	Title   *string                 `json:"title,omitempty"`
	Text    *string                 `json:"text,omitempty"`
	Prompt  *string                 `json:"prompt,omitempty"`
	Paused  *bool                   `json:"paused,omitempty"`
	When    string                  `json:"when,omitempty"`
	Repeat  *personalScheduleRepeat `json:"repeat,omitempty"`
	OnEvent []string                `json:"on_event,omitempty"`
	Cron    string                  `json:"cron,omitempty"`
}

func (c personalScheduleChangeInput) changesTime() bool {
	return c.When != "" || c.Repeat != nil || c.OnEvent != nil || c.Cron != ""
}

func personalDecodeScheduleChange(r pa.Request) (personalScheduleChangeInput, error) {
	in, _, err := personalDecodeScheduleChangeRef(r)
	return in, err
}

// personalDecodeScheduleChangeRef also returns the mark of the proposal
// (personalCall Ref, 1.83 Fehler 1).
func personalDecodeScheduleChangeRef(r pa.Request) (personalScheduleChangeInput, string, error) {
	var call personalCall
	in, err := personalDecodeScheduleCall(r, &call)
	return in, call.Ref, err
}

func personalDecodeScheduleCall(r pa.Request, call *personalCall) (personalScheduleChangeInput, error) {
	var in personalScheduleChangeInput
	if err := toolcatalog.DecodeArgs(r.Args, call); err != nil {
		return in, err
	}
	if capID, ok := personalScheduleManageNames[call.Tool]; !ok || capID != r.Tool || r.Tool == personalScheduleList {
		return in, errPersonalInvalid
	}
	if r.Tool != personalScheduleUpdate {
		var only struct {
			ID string `json:"id"`
		}
		if err := toolcatalog.DecodeArgs(call.Args, &only); err != nil {
			return in, err
		}
		in.ID = only.ID
	} else if err := toolcatalog.DecodeArgs(call.Args, &in); err != nil {
		return in, err
	}
	if !personalIDPattern.MatchString(in.ID) {
		return in, errPersonalInvalid
	}
	return in, nil
}

func personalCheckScheduleMutation(_ context.Context, _ auth.User, r pa.Request) error {
	_, err := personalDecodeScheduleChange(r)
	return err
}

type personalScheduleMutation struct {
	// Old is the digest of the content of the schedule as approved – not
	// of its runs: a run in between is no conflict (1.83, Fehler 1).
	Old  string  `json:"old"`
	Kind string  `json:"kind"`
	Task pa.Task `json:"task"`
}

// personalScheduleContent is what a person approves of a schedule: kind,
// texts, rule and pause, never the state of its runs.
func personalScheduleContent(t pa.Task) pa.Task {
	out := pa.Task{ID: t.ID, Title: t.Title, Prompt: t.Prompt, Text: t.Text, Repeat: t.Repeat, On: t.On,
		Paused: t.Paused, Action: personalScheduledKind(t)}
	out.Repeat.Times, out.Repeat.Days, out.On = slices.Clone(t.Repeat.Times), slices.Clone(t.Repeat.Days), slices.Clone(t.On)
	return out
}

func personalScheduleContentDigest(t pa.Task) string {
	return personalDigest(personalScheduleContent(t))
}

func personalChangedSchedule(u auth.User, t pa.Task, in personalScheduleChangeInput, now time.Time, zone *time.Location) (pa.Task, error) {
	kind := personalScheduledKind(t)
	if (kind == personalRemindAction && in.Prompt != nil) || (kind == "agent" && in.Text != nil) {
		return t, errPersonalInvalid
	}
	if in.Title != nil {
		t.Title = *in.Title
	}
	if in.Prompt != nil {
		t.Prompt = *in.Prompt
	}
	if in.Text != nil {
		t.Text = *in.Text
	}
	if in.Paused != nil {
		t.Paused = *in.Paused
	}
	if in.changesTime() {
		raw := personalScheduleInput{Kind: kind, Title: t.Title, Text: t.Text, When: in.When,
			Repeat: in.Repeat, OnEvent: in.OnEvent, Cron: in.Cron}
		if kind == "agent" {
			raw.Prompt = t.Prompt
		}
		checked, next, err := raw.task(u, now, zone)
		if err != nil {
			return t, err
		}
		t.Title, t.Prompt, t.Text, t.Repeat, t.On = checked.Title, checked.Prompt, checked.taskText(), checked.Repeat, checked.On
		t.Last, t.Next, t.Runs = time.Time{}, next.UTC(), 0
		t.SnoozedUntil, t.ImmediateAt = time.Time{}, time.Time{}
		t.LastReminder = nil
		return t, nil
	}
	if in.Title == nil && in.Prompt == nil && in.Text == nil && in.Paused == nil {
		return t, errPersonalInvalid
	}
	// Text edits and pause/resume do not change the existing recurrence
	// or reopen a one-time event whose time is now past.
	check := personalTaskInput{Title: t.Title, Prompt: t.Prompt, Action: &kind, Text: &t.Text,
		Repeat: t.Repeat, On: slices.Clone(t.On)}
	check.Repeat.Times, check.Repeat.Days = slices.Clone(t.Repeat.Times), slices.Clone(t.Repeat.Days)
	if err := check.check(); err != nil {
		return t, err
	}
	t.Title, t.Prompt, t.Text = check.Title, check.Prompt, check.taskText()
	return t, nil
}

func (s *Server) personalPrepareScheduleMutation(_ context.Context, u auth.User, r pa.Request) (pa.Preview, error) {
	in, mark, err := personalDecodeScheduleChangeRef(r)
	if err != nil {
		return pa.Preview{}, err
	}
	now, zone, fresh := s.personalNow(), s.personalZone(), s.personalFresh(u)
	ref := personalScheduleRef(mark, now)
	var plan personalScheduleMutation
	err = s.personalTxn(u, false, func(a *personalAccount) error {
		idx := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == in.ID })
		if idx < 0 {
			return errPersonalMissing
		}
		t := a.Tasks[idx]
		// Only the content goes into the preview: a run of the schedule
		// while the approval waits changes neither it nor its digest.
		plan = personalScheduleMutation{Old: personalScheduleContentDigest(t), Kind: personalScheduledKind(t), Task: personalScheduleContent(t)}
		if r.Tool == personalScheduleRun && (a.Settings.Paused || t.Paused ||
			t.Repeat.Kind == "event" && !fresh.Role.CanAdminister()) {
			return errPersonalDenied
		}
		if r.Tool == personalScheduleUpdate {
			next, err := personalChangedSchedule(fresh, t, in, ref, zone)
			if err != nil {
				return err
			}
			plan.Task = personalScheduleContent(next)
			if in.changesTime() {
				plan.Task.Next = next.Next // seen from the proposal: stable
				if next.Repeat.Kind == "once" && personalTaskNext(pa.Task{Repeat: next.Repeat}, now, zone).IsZero() {
					return errPersonalTimePassed
				}
			}
		}
		return nil
	})
	if err != nil {
		return pa.Preview{}, err
	}
	info := plan.Task.Title
	if !plan.Task.Next.IsZero() {
		info += " · " + personalScheduleNextText(plan.Task.Next, zone, personalEnglishOf(r.Prompt))
	}
	switch r.Tool {
	case personalScheduleUpdate, personalScheduleRun:
		if plan.Task.Paused {
			info += "\nPausiert"
		} else {
			info += "\nAktiv"
		}
		if plan.Kind == personalRemindAction {
			info += "\n" + plan.Task.Text
		} else {
			info += "\n" + plan.Task.Prompt
		}
		if plan.Task.Repeat.Kind == "event" {
			info += "\nNAS-Meldungen: " + strings.Join(plan.Task.On, ", ")
		} else {
			info += "\nZeitplan: " + personalScheduleRuleText(plan.Task.Repeat)
		}
	}
	raw, err := json.Marshal(plan)
	return pa.Preview{Title: s.personal.tools[r.Tool].Title, Text: info, Data: raw}, err
}

func (s *Server) personalApplyScheduleMutation(ctx context.Context, u auth.User, r pa.Request, p pa.Preview) (pa.Result, error) {
	in, mark, err := personalDecodeScheduleChangeRef(r)
	var approved personalScheduleMutation
	if err != nil || json.Unmarshal(p.Data, &approved) != nil || approved.Task.ID != in.ID {
		return pa.Result{}, errors.Join(pa.ErrNoEffect, errPersonalInvalid)
	}
	now, zone := s.personalNow(), s.personalZone()
	ref := personalScheduleRef(mark, now)
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		current := s.personalFresh(u)
		if a.Settings.Paused || personalCap(s.personal.tools[r.Tool], a, current).Effective == pa.Never {
			return errPersonalDenied
		}
		idx := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == in.ID })
		if idx < 0 {
			return errPersonalMissing
		}
		task := &a.Tasks[idx]
		if personalScheduleContentDigest(*task) != approved.Old || personalScheduledKind(*task) != approved.Kind {
			return errPersonalConflict
		}
		switch r.Tool {
		case personalScheduleUpdate:
			t, err := personalChangedSchedule(current, *task, in, ref, zone)
			if err != nil {
				return err
			}
			if personalScheduleContentDigest(t) != personalScheduleContentDigest(approved.Task) {
				return errPersonalConflict
			}
			if in.changesTime() {
				// The rule as approved, its first run from now on.
				if t.Repeat.Kind != "event" {
					t.Next = personalTaskNext(t, now, zone)
					if t.Next.IsZero() {
						return errPersonalTimePassed
					}
				}
			}
			*task = t
		case personalScheduleDelete:
			a.Tasks = slices.Delete(a.Tasks, idx, idx+1)
			delete(a.TaskOrigins, in.ID)
		case personalScheduleRun:
			if task.Paused || task.Repeat.Kind == "event" && !current.Role.CanAdminister() {
				return errPersonalDenied
			}
			if task.Action == personalRemindAction {
				if task.ImmediateAt.IsZero() {
					task.ImmediateAt = now.UTC()
				}
			} else if _, err := s.personalTaskEnqueue(current, a, task, "manual:"+personalDigest(r.RequestID)[:28], time.Time{}, ""); err != nil {
				return err
			}
		default:
			return errPersonalInvalid
		}
		return nil
	})
	if err != nil {
		for _, noEffect := range []error{errPersonalDenied, errPersonalMissing, errPersonalConflict, errPersonalInvalid, errPersonalTaskPast, errPersonalTimePassed, context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, noEffect) {
				return pa.Result{}, errors.Join(pa.ErrNoEffect, err)
			}
		}
		return pa.Result{}, err
	}
	title := approved.Task.Title
	text, link := "Geändert.", "/agent?task="+url.QueryEscape(in.ID)
	switch r.Tool {
	case personalScheduleRun:
		text = "Ein einmaliger Lauf wurde eingeplant. Die Wiederholung bleibt unverändert."
	case personalScheduleDelete:
		text, link = "Zeitplan gelöscht. Frühere Ergebnisse bleiben erhalten.", "/agent"
	}
	return pa.Result{Title: title, Text: fmt.Sprintf("%s · %s", title, text), Link: link}, nil
}
