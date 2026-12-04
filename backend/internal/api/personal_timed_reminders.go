package api

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

const (
	personalRemindAction      = "remind"
	personalReminderFallback  = "Weise nur auf die geplante lokale Erinnerung hin. Verwende keine Werkzeuge."
	personalReminderCatchup   = 12 * time.Hour
	personalReminderLateAfter = 30 * time.Second
	// personalReminderOpen: a reminder's run record still open after this
	// was interrupted (titand stopped between claim and dispatch).
	personalReminderOpen = 10 * time.Minute
	// personalReminderKeep: a one-time reminder that went off stays in the
	// list as done this long, then it is removed at the next write.
	personalReminderKeep = 30 * 24 * time.Hour
)

func personalReminderTextOK(text string) bool {
	n := utf8.RuneCountInString(text)
	return n >= 3 && n <= 300 && utf8.ValidString(text) &&
		!strings.ContainsAny(text, "\r\n\x00") && !personalMemorySecret.MatchString(text)
}

type personalReminder struct {
	ID, Original, Text, Link, Tag string
	Due                           time.Time
	Claimed                       time.Time
	// Run is the record of this occurrence (1.83, B.2); English the
	// language of the push for the person.
	Run     string
	English bool
}

func personalReminderTitle(r personalReminder) string {
	return pick(r.English, "Erinnerung", "Reminder")
}

// personalReminderEnglish: the language the person chose for the Agent,
// else the language of the reminder's own text.
func personalReminderEnglish(a *personalAccount, t *pa.Task) bool {
	if p := a.Settings.Profile; p != nil && p.Language != "" {
		return p.Language == "en"
	}
	return personalEnglishOf(t.Title + "\n" + t.Text)
}

// pruneDoneReminders removes one-time reminders done more than 30 days
// ago. It runs inside writes that happen anyway, never on its own.
func (a *personalAccount) pruneDoneReminders(now time.Time) {
	for i := 0; i < len(a.Tasks); {
		if personalReminderExpired(a.Tasks[i], now) {
			delete(a.TaskOrigins, a.Tasks[i].ID)
			a.Tasks = slices.Delete(a.Tasks, i, i+1)
			continue
		}
		i++
	}
}

func personalReminderExpired(t pa.Task, now time.Time) bool {
	return t.Action == personalRemindAction && !t.Done.IsZero() && now.Sub(t.Done) > personalReminderKeep &&
		t.Next.IsZero() && (t.SnoozedUntil.IsZero() || !t.SnoozedUntil.After(now)) && t.ImmediateAt.IsZero()
}

// personalScheduledDue also advertises snoozes to the broker's wake-up
// cache. A snoozed occurrence never changes the regular recurrence.
func personalScheduledDue(t pa.Task) time.Time {
	if t.Paused {
		return time.Time{}
	}
	due := t.Next
	if t.Action == personalRemindAction {
		for _, extra := range []time.Time{t.SnoozedUntil, t.ImmediateAt} {
			if !extra.IsZero() && (due.IsZero() || extra.Before(due)) {
				due = extra
			}
		}
	}
	return due
}

func personalClaimReminder(a *personalAccount, t *pa.Task, now time.Time, zone *time.Location) (personalReminder, bool) {
	due := personalScheduledDue(*t)
	if due.IsZero() || due.After(now) {
		return personalReminder{}, false
	}
	if due.Equal(t.SnoozedUntil) {
		t.SnoozedUntil = time.Time{}
	}
	immediate := due.Equal(t.ImmediateAt)
	if immediate {
		t.ImmediateAt = time.Time{}
	}
	if due.Equal(t.Next) { // coincident snooze and regular time count once
		t.Last, t.Runs = due, t.Runs+1
		t.Next = personalTaskNext(*t, now, zone)
	}
	if t.Repeat.Kind == "once" && t.Next.IsZero() && t.Done.IsZero() {
		t.Done = now.UTC() // 1.83 (B.2): shown as done, gone 30 days later
	}
	if t.LastReminder != nil && t.LastReminder.Due.Equal(due) {
		return personalReminder{}, false
	}
	receipt := &pa.ReminderRun{Due: due, Claimed: now.UTC(), Status: "uncertain"}
	t.LastReminder = receipt
	trigger := "time"
	if immediate {
		trigger = "manual"
	}
	run := pa.RunRecord{ID: personalRunID(t.ID, fmt.Sprintf("remind:%d", due.UnixNano())), TaskID: t.ID, Trigger: trigger,
		Attempt: 1, Queued: now.UTC(), Started: now.UTC(), Status: "running"}
	if now.Sub(due) > personalReminderCatchup {
		receipt.Status = "missed"
		run.Status, run.Error, run.Ended = "skipped", "missed", now.UTC()
		a.recordTaskRun(run)
		return personalReminder{}, false
	}
	if !personalReminderTextOK(t.Text) {
		receipt.Status = "cancelled"
		run.Status, run.Error, run.Ended = "cancelled", "invalid_text", now.UTC()
		a.recordTaskRun(run)
		return personalReminder{}, false
	}
	a.recordTaskRun(run)
	english := personalReminderEnglish(a, t)
	text := t.Text
	if now.Sub(due) > personalReminderLateAfter {
		text += pick(english, " (verpasst um ", " (missed at ") + due.In(zone).Format("15:04") + ")"
	}
	tag := fmt.Sprintf("personal-agent-remind-%s-%d", t.ID, due.Unix())
	if immediate {
		tag = fmt.Sprintf("personal-agent-remind-%s-manual-%d", t.ID, due.UnixNano())
	}
	return personalReminder{ID: t.ID, Original: t.Text, Text: text, Due: due, Claimed: receipt.Claimed,
		Link: "/agent?task=" + url.QueryEscape(t.ID), Tag: tag, Run: run.ID, English: english}, true
}

func personalCurrentReminder(a *personalAccount, remind personalReminder) *pa.Task {
	for i := range a.Tasks {
		t := &a.Tasks[i]
		r := t.LastReminder
		if t.ID == remind.ID && t.Action == personalRemindAction && r != nil &&
			r.Status == "uncertain" && r.Due.Equal(remind.Due) && r.Claimed.Equal(remind.Claimed) {
			return t
		}
	}
	return nil
}

func (s *Server) personalReminderDispatch(u auth.User, remind personalReminder, send func(auth.User, personalReminder) bool, now time.Time) error {
	active := false
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		t := personalCurrentReminder(a, remind)
		active = t != nil && !a.Settings.Paused && !t.Paused && t.Text == remind.Original && t.LastReminder.Decision == ""
		return nil
	}); err != nil {
		return err
	}
	status := "cancelled"
	if active {
		status = "unavailable"
		if send(u, remind) {
			status = "submitted"
		}
	}
	return s.personalTxn(u, true, func(a *personalAccount) error {
		if t := personalCurrentReminder(a, remind); t != nil {
			t.LastReminder.Status = status
			if status == "submitted" {
				t.LastReminder.Submitted = now.UTC()
			}
		}
		// 1.83 (B.2): the run of this occurrence, done when handed to a
		// channel (not proof of receipt on a device).
		for i := range a.RunRecords {
			r := &a.RunRecords[i]
			if r.ID != remind.Run || !r.Ended.IsZero() {
				continue
			}
			r.Ended = now.UTC()
			switch status {
			case "submitted":
				r.Status = "done"
			case "unavailable":
				r.Status, r.Error = "failed", "no_channel"
			default:
				r.Status, r.Error = "cancelled", "reminder_changed"
			}
		}
		return nil
	})
}

func (s *Server) personalSendReminder(u auth.User, reminder personalReminder) bool {
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled || personalKey(current) != personalKey(u) {
		return false
	}
	submitted := false
	// Do not suppress a timed reminder when the Agent is in view.
	if s.opts.Notify != nil && current.Role.CanAdminister() {
		s.opts.Notify.NotifyTo(notify.Info, "personal_agent_reminder", reminder.Text,
			[]notify.Target{{User: current.Name, Bell: true}}, false,
			notify.About{Ref: "agent", Link: reminder.Link})
		submitted = true
	}
	if s.opts.WebPush != nil {
		s.opts.WebPush.SendTo(current.Name, webpush.Message{
			Title: personalReminderTitle(reminder), Body: reminder.Text, URL: reminder.Link, Tag: reminder.Tag,
		})
		submitted = true
	}
	return submitted
}

// personalReminderAction accepts only a browser session belonging to the
// task's account. A push link only selects a task; it cannot change state.
func (s *Server) personalReminderAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string    `json:"action"`
		Due    time.Time `json:"due"`
	}
	if !readPersonalJSON(w, r, &in) {
		return
	}
	task, err := s.personalDecideReminder(currentUser(r), r.PathValue("id"), in.Action, in.Due, time.Now())
	personalRespond(w, task, err)
}

func (s *Server) personalDecideReminder(u auth.User, id, action string, due, now time.Time) (pa.Task, error) {
	var out pa.Task
	zone := s.personalZone()
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		at := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == id && t.Action == personalRemindAction })
		if at < 0 {
			return errPersonalMissing
		}
		t := &a.Tasks[at]
		r := t.LastReminder
		if due.IsZero() || r == nil || !r.Due.Equal(due) || r.Decision != "" || r.Status == "cancelled" {
			return errPersonalConflict
		}
		var until time.Time
		switch action {
		case "done":
		case "10min":
			until = now.Add(10 * time.Minute)
		case "1h":
			until = now.Add(time.Hour)
		case "tomorrow":
			day := now.In(zone).AddDate(0, 0, 1)
			until = personalTaskWall(day, due.In(zone).Format("15:04"), zone)
			if until.IsZero() || !until.After(now) {
				return errPersonalInvalid
			}
		default:
			return errPersonalInvalid
		}
		// At most one deferred repeat per reminder. The most recent
		// choice replaces or clears any earlier outstanding snooze.
		r.Decision, t.SnoozedUntil = action, until.UTC()
		out = *t
		return nil
	})
	return out, err
}
