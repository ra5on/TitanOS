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

func personalClaimReminder(t *pa.Task, now time.Time, zone *time.Location) (personalReminder, bool) {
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
	if t.LastReminder != nil && t.LastReminder.Due.Equal(due) {
		return personalReminder{}, false
	}
	receipt := &pa.ReminderRun{Due: due, Claimed: now.UTC(), Status: "uncertain"}
	t.LastReminder = receipt
	if now.Sub(due) > personalReminderCatchup {
		receipt.Status = "missed"
		return personalReminder{}, false
	}
	if !personalReminderTextOK(t.Text) {
		receipt.Status = "cancelled"
		return personalReminder{}, false
	}
	text := t.Text
	if now.Sub(due) > personalReminderLateAfter {
		text += " (verpasst um " + due.In(zone).Format("15:04") + ")"
	}
	tag := fmt.Sprintf("personal-agent-remind-%s-%d", t.ID, due.Unix())
	if immediate {
		tag = fmt.Sprintf("personal-agent-remind-%s-manual-%d", t.ID, due.UnixNano())
	}
	return personalReminder{ID: t.ID, Original: t.Text, Text: text, Due: due, Claimed: receipt.Claimed,
		Link: "/agent?task=" + url.QueryEscape(t.ID), Tag: tag}, true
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
			Title: "Erinnerung", Body: reminder.Text, URL: reminder.Link, Tag: reminder.Tag,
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
