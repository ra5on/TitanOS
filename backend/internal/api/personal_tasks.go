package api

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// Scheduled tasks of the personal Agent (1.55, PLAN §139, owner
// 29.11.2026: "dass ich geplante Aufgaben manuell erstellen kann. Zum
// Beispiel Titel, die Anweisung und wann er das ausführen soll. An
// bestimmten Tagen, zu bestimmten Uhrzeiten, mit Wiederholungen"). The
// decisions of the round of questions: on the page Aufträge, repetition
// as in the calendar.
//
// A task is not a second engine: at its time the scheduler puts one
// ordinary chat.ask job with the instruction into the queue, in the chat
// of the task. Everything after that – tools, rights, approval cards,
// notices – is the Agent as if the person had typed the instruction then.
// A change at "Nachfragen" waits on its card; nothing runs with more
// rights than the person has.
//
// Runs missed while the NAS was off are caught up once, not one by one.

const (
	personalTasksMax   = 50
	personalTaskPrompt = 8000
	personalTaskTitle  = 120
	personalTaskTimes  = 12
)

var errPersonalTaskPast = errors.New("scheduled time has passed")

var personalTaskClock = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// personalTaskCheck checks a repetition and puts it in order.
func personalTaskCheck(r *pa.Repeat) error {
	if r.Kind == "event" || r.Kind == "monitor" {
		// 1.76: started by messages of the NAS, not by the clock; 1.83
		// (AP G): "monitor", the analysis of alarms, made by titand only.
		*r = pa.Repeat{Kind: r.Kind, Start: time.Now().Format(time.DateOnly)}
		return nil
	}
	if len(r.Times) == 0 || len(r.Times) > personalTaskTimes {
		return errPersonalInvalid
	}
	for _, t := range r.Times {
		if !personalTaskClock.MatchString(t) {
			return errPersonalInvalid
		}
	}
	slices.Sort(r.Times)
	r.Times = slices.Compact(r.Times)
	if _, err := time.Parse(time.DateOnly, r.Start); err != nil {
		return errPersonalInvalid
	}
	switch r.Kind {
	case "once", "monthly", "yearly":
		r.Every, r.Days = max(r.Every, 1), nil
		if r.Kind == "once" {
			r.Times, r.End, r.EndDate, r.EndCount = r.Times[:1], "", "", 0
		}
	case "days":
		r.Days = nil
		if r.Every < 1 || r.Every > 365 {
			return errPersonalInvalid
		}
	case "weekdays":
		r.Every = 1
		if len(r.Days) == 0 || len(r.Days) > 7 {
			return errPersonalInvalid
		}
		for _, d := range r.Days {
			if d < 0 || d > 6 {
				return errPersonalInvalid
			}
		}
		slices.Sort(r.Days)
		r.Days = slices.Compact(r.Days)
	case "hours":
		r.Days, r.Times = nil, r.Times[:1]
		if r.Every < 1 || r.Every > 168 {
			return errPersonalInvalid
		}
	default:
		return errPersonalInvalid
	}
	switch r.End {
	case "", "never":
		r.End, r.EndDate, r.EndCount = "", "", 0
	case "date":
		end, err := time.Parse(time.DateOnly, r.EndDate)
		start, _ := time.Parse(time.DateOnly, r.Start)
		if err != nil || end.Before(start) {
			return errPersonalInvalid
		}
		r.EndCount = 0
	case "count":
		if r.EndCount < 1 || r.EndCount > 10000 {
			return errPersonalInvalid
		}
		r.EndDate = ""
	default:
		return errPersonalInvalid
	}
	return nil
}

// personalTaskWall chooses the first occurrence of an ambiguous time.
// For a clock moved forward, carry the minutes through the gap (02:30
// becomes 03:30 for a one-hour jump). time.Date alone does not promise
// which side of a transition it picks.
func personalTaskWall(day time.Time, clock string, zone *time.Location) time.Time {
	if !personalTaskClock.MatchString(clock) {
		return time.Time{}
	}
	h, _ := strconv.Atoi(clock[:2])
	m, _ := strconv.Atoi(clock[3:])
	wall := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, time.UTC)
	// Search the zone intervals in chronological order. Each possible
	// instant lies within the offsets of the time zones supported by IANA.
	limit := wall.Add(48 * time.Hour)
	for probe := wall.Add(-48 * time.Hour); !probe.After(limit); {
		local := probe.In(zone)
		_, offset := local.Zone()
		_, next := local.ZoneBounds()
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if !candidate.Before(probe) && (next.IsZero() || candidate.Before(next)) {
			return candidate.In(zone)
		}
		if next.IsZero() || !next.After(probe) || next.After(limit) {
			break
		}
		_, nextOffset := next.In(zone).Zone()
		gapStart := next.UTC().Add(time.Duration(offset) * time.Second)
		gapEnd := next.UTC().Add(time.Duration(nextOffset) * time.Second)
		if !wall.Before(gapStart) && wall.Before(gapEnd) {
			return candidate.In(zone)
		}
		probe = next
	}
	return time.Time{}
}

// personalTaskNext is the first run of a task after a moment, in the
// zone of the NAS; zero when none is left (once done, end reached).
func personalTaskNext(t pa.Task, after time.Time, zone *time.Location) time.Time {
	r := t.Repeat
	if r.Kind == "event" || r.Kind == "monitor" {
		return time.Time{}
	}
	if r.End == "count" && t.Runs >= r.EndCount {
		return time.Time{}
	}
	start, err := time.ParseInLocation(time.DateOnly, r.Start, zone)
	if err != nil || len(r.Times) == 0 {
		return time.Time{}
	}
	var until time.Time
	if r.End == "date" {
		if d, err := time.ParseInLocation(time.DateOnly, r.EndDate, zone); err == nil {
			until = d.AddDate(0, 0, 1) // the whole last day
		}
	}
	at := func(day time.Time, clock string) time.Time { return personalTaskWall(day, clock, zone) }
	ok := func(x time.Time) bool {
		return !x.IsZero() && x.After(after) && (until.IsZero() || x.Before(until))
	}
	if r.Kind == "hours" {
		first := at(start, r.Times[0])
		step := time.Duration(r.Every) * time.Hour
		if first.IsZero() || step <= 0 {
			return time.Time{}
		}
		if ok(first) {
			return first
		}
		n := after.Sub(first)/step + 1
		x := first.Add(n * step)
		if ok(x) {
			return x
		}
		return time.Time{}
	}
	if r.Kind == "once" {
		if x := at(start, r.Times[0]); ok(x) && t.Runs == 0 {
			return x
		}
		return time.Time{}
	}
	day := start
	if a := after.In(zone); a.After(day) {
		day = time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, zone)
	}
	// Five years of days at most: every repetition has a run in it.
	for i := 0; i < 366*5; i++ {
		d := day.AddDate(0, 0, i)
		if !until.IsZero() && !d.Before(until) {
			break
		}
		if !personalTaskOnDay(r, start, d) {
			continue
		}
		var first time.Time
		for _, c := range r.Times {
			if x := at(d, c); ok(x) && (first.IsZero() || x.Before(first)) {
				first = x
			}
		}
		if !first.IsZero() {
			return first
		}
	}
	return time.Time{}
}

func personalTaskOnDay(r pa.Repeat, start, d time.Time) bool {
	switch r.Kind {
	case "days":
		days := int(time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.UTC).Sub(time.Date(start.Year(), start.Month(), start.Day(), 12, 0, 0, 0, time.UTC)).Hours() / 24)
		return days >= 0 && r.Every > 0 && days%r.Every == 0
	case "weekdays":
		return slices.Contains(r.Days, int(d.Weekday()))
	case "monthly":
		months := (d.Year()-start.Year())*12 + int(d.Month()) - int(start.Month())
		if months < 0 || r.Every <= 0 || months%r.Every != 0 {
			return false
		}
		// The 31st runs on the last day of shorter months.
		last := time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, d.Location()).Day()
		return d.Day() == min(start.Day(), last)
	case "yearly":
		if d.Month() != start.Month() || d.Year() < start.Year() {
			return false
		}
		last := time.Date(d.Year(), d.Month()+1, 0, 0, 0, 0, 0, d.Location()).Day()
		return d.Day() == min(start.Day(), last)
	}
	return false
}

// personalTaskView is a task in the list, with the zone of the NAS.
type personalTaskView struct {
	pa.Task
	Zone string `json:"zone,omitempty"`
	// Autonomy (1.83, AP E-a) is what the task's runs may do now.
	Autonomy *personalAutonomy `json:"autonomy,omitempty"`
	// 1.83 (AP E.3): the open approvals of the task's runs, the run they
	// wait in (the link of the card) and a run the person may continue now
	// ("Jetzt fortsetzen"). List only.
	Approvals    int    `json:"approvals,omitempty"`
	ApprovalsRun string `json:"approvalsRun,omitempty"`
	ResumeRun    string `json:"resumeRun,omitempty"`
	// DefaultMinutes (1.83, AP F.3) is the time limit of a run while the
	// task sets none: 20 for a task about mail, else 15.
	DefaultMinutes int `json:"defaultMinutes,omitempty"`
}

// personalTaskApprovals fills in the approvals of a task for the list.
func (a *personalAccount) personalTaskApprovals(v *personalTaskView) {
	for _, ap := range a.Approvals {
		if ap.TaskID == v.ID && personalApprovalOpen(ap.State) {
			v.Approvals++
			if v.ApprovalsRun == "" {
				v.ApprovalsRun = ap.RunID
			}
		}
	}
	for i := len(a.RunRecords) - 1; i >= 0; i-- {
		r := a.RunRecords[i]
		if r.TaskID == v.ID && len(r.Approvals) > 0 && r.ResumedBy == "" && (r.ResumeDue || r.Ended.IsZero() && r.Status == "waiting_approval") {
			v.ResumeRun = r.ID
			break
		}
	}
}

// personalTaskInput is a task as the page sends it.
type personalTaskInput struct {
	Title  string    `json:"title"`
	Prompt string    `json:"prompt"`
	Repeat pa.Repeat `json:"repeat"`
	Paused *bool     `json:"paused"`
	On     []string  `json:"on"`
	Action *string   `json:"action"`
	Text   *string   `json:"text"`
	// Limits (1.83, AP D): time, rounds, calls, retries; nil keeps them.
	Limits *pa.TaskLimits `json:"limits"`
	// Allow (1.83, AP E.6): the task's Allow list; nil keeps it.
	Allow *[]string `json:"allow"`
	// WaitForApprovals (1.83, AP E.12): nil keeps it.
	WaitForApprovals *bool `json:"waitForApprovals"`
	// Template (1.83, AP F.6) names the template a new task comes from.
	Template string `json:"template,omitempty"`
}

func (in *personalTaskInput) check() error {
	in.Title, in.Prompt = strings.TrimSpace(in.Title), strings.TrimSpace(in.Prompt)
	action := in.taskAction()
	switch action {
	case personalRemindAction:
		if in.Text == nil || in.Repeat.Kind == "event" {
			return errPersonalInvalid
		}
		text := strings.TrimSpace(*in.Text)
		if !personalReminderTextOK(text) {
			return errPersonalInvalid
		}
		in.Text = &text
		// If rolled back, an older worker sees a benign instruction
		// without private reminder text. It cannot deliver the reminder.
		in.Prompt = personalReminderFallback
	case "", "agent":
		if in.Text != nil && *in.Text != "" {
			return errPersonalInvalid
		}
	default:
		return errPersonalInvalid
	}
	if in.Title == "" || utf8.RuneCountInString(in.Title) > personalTaskTitle || in.Prompt == "" || len(in.Prompt) > personalTaskPrompt ||
		!utf8.ValidString(in.Title+in.Prompt) || strings.ContainsAny(in.Title, "\r\n\x00") || strings.ContainsRune(in.Prompt, 0) {
		return errPersonalInvalid
	}
	if err := personalTaskLimitsCheck(in.Limits); err != nil {
		return err
	}
	if _, ok := personalTaskTemplateByID(in.Template); in.Template != "" && (!ok || action == personalRemindAction) {
		return errPersonalInvalid
	}
	if in.Allow != nil {
		if action == personalRemindAction && len(*in.Allow) > 0 {
			return errPersonalInvalid // a reminder runs no model
		}
		allow, err := personalTaskAllowCheck(*in.Allow)
		if err != nil {
			return err
		}
		in.Allow = &allow
	}
	if in.Repeat.Kind == "event" {
		slices.Sort(in.On)
		in.On = slices.Compact(in.On)
		if len(in.On) == 0 {
			return errPersonalInvalid
		}
		for _, g := range in.On {
			if _, ok := personalEventGroups[g]; !ok {
				return errPersonalInvalid
			}
		}
	} else {
		in.On = nil
	}
	return personalTaskCheck(&in.Repeat)
}

func (in personalTaskInput) taskAction() string {
	if in.Action == nil {
		return ""
	}
	return *in.Action
}

func (in personalTaskInput) taskText() string {
	if in.Text == nil {
		return ""
	}
	return *in.Text
}

func (s *Server) personalTasks(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var out any
	var in personalTaskInput
	write := r.Method != http.MethodGet
	if write && !readPersonalJSON(w, r, &in) {
		return
	}
	err := s.personalTxn(u, write, func(a *personalAccount) error {
		switch r.Method {
		case http.MethodPost:
			if err := in.check(); err != nil {
				return err
			}
			if len(a.Tasks) >= personalTasksMax {
				return errPersonalFull
			}
			if in.taskAction() != personalRemindAction && personalCap(s.personal.tools["chat.ask"], a, s.personalFresh(u)).Effective == pa.Never {
				return errPersonalDenied
			}
			if in.Repeat.Kind == "event" && !u.Role.CanAdminister() {
				return errPersonalDenied // messages of the NAS are for owners and administrators
			}
			if in.Repeat.Kind == "monitor" {
				return errPersonalInvalid // only titand makes the task of alarm analyses
			}
			now := time.Now()
			t := pa.Task{ID: personalID(), Title: in.Title, Prompt: in.Prompt, Repeat: in.Repeat, On: in.On, Created: now.UTC(),
				Action: in.taskAction(), Text: in.taskText(), CreatedBy: "person", Limits: in.Limits, Template: in.Template}
			if in.Allow != nil {
				t.Allow = *in.Allow
			}
			if in.Paused != nil {
				t.Paused = *in.Paused
			}
			if in.WaitForApprovals != nil && t.Action != personalRemindAction {
				t.WaitForApprovals = *in.WaitForApprovals
			}
			t.Next = personalTaskNext(t, now, s.personalZone())
			if t.Repeat.Kind == "once" && t.Next.IsZero() {
				return errPersonalTaskPast
			}
			a.Tasks = append(a.Tasks, t)
			if a.TaskOrigins == nil {
				a.TaskOrigins = map[string]string{}
			}
			a.TaskOrigins[t.ID] = personalOrigin(r)
			out = t
			return nil
		}
		// 1.83: with the zone of the NAS the times run in; a one-time
		// reminder done more than 30 days ago is hidden until the next
		// write removes it.
		zone := s.personalZone().String()
		list := []personalTaskView{}
		now := time.Now()
		changeFree := personalCap(s.personal.tools["change.free"], a, s.personalFresh(u)).Effective
		for _, t := range a.Tasks {
			if !personalReminderExpired(t, now) {
				t.State = a.personalTaskStateOf(&t)
				view := personalTaskView{Task: t, Zone: zone, Autonomy: s.personalAutonomyOf(a, changeFree, t)}
				if t.Action != personalRemindAction {
					view.DefaultMinutes = personalRunMinutes
					if personalMailTask(t) {
						view.DefaultMinutes = personalMailTaskMinutes
					}
				}
				a.personalTaskApprovals(&view)
				list = append(list, view)
			}
		}
		out = list
		return nil
	})
	if out == nil {
		out = []pa.Task{}
	}
	personalRespond(w, out, err)
}

func (s *Server) personalTask(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	var out any = map[string]bool{"ok": true}
	var in personalTaskInput
	if r.Method == http.MethodPut && !readPersonalJSON(w, r, &in) {
		return
	}
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		at := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == id })
		if at < 0 {
			return errPersonalMissing
		}
		t := &a.Tasks[at]
		switch r.Method {
		case http.MethodDelete:
			// The run already in the queue stays (it is a job like any other);
			// the next ones never come.
			a.Tasks = slices.Delete(a.Tasks, at, at+1)
			delete(a.TaskOrigins, id)
			return nil
		case http.MethodPut:
			rescheduledOnce := false
			if in.Title == "" && in.Prompt == "" && in.Action == nil && in.Text == nil && in.Repeat.Kind == "" && in.Paused == nil && (in.Limits != nil || in.Allow != nil || in.WaitForApprovals != nil) {
				// 1.83 (AP D, AP E): the limits of runs, the Allow list or
				// "wait for approvals" only.
				if t.Action == personalRemindAction {
					return errPersonalInvalid
				}
				if in.WaitForApprovals != nil {
					t.WaitForApprovals = *in.WaitForApprovals
				}
				if err := personalTaskLimitsCheck(in.Limits); err != nil {
					return err
				}
				if in.Limits != nil {
					t.Limits = personalTaskLimitsOrNil(in.Limits)
				}
				if in.Allow != nil {
					allow, err := personalTaskAllowCheck(*in.Allow)
					if err != nil {
						return err
					}
					t.Allow = allow
				}
				out = *t
				return nil
			}
			if in.Paused != nil && !*in.Paused && t.Paused {
				// Continuing a paused task acknowledges what paused it.
				t.Failures, t.Escalation = 0, nil
			}
			if in.Title == "" && in.Prompt == "" && in.Action == nil && in.Text == nil && in.Repeat.Kind == "" && in.Paused != nil {
				// Pause or continue only.
				t.Paused = *in.Paused
				if t.Action == personalRemindAction {
					// Keep the occurrence so the ordinary catch-up
					// policy applies if it fell during the pause.
					out = *t
					return nil
				}
			} else {
				// Old clients omit these fields. Editing must not turn a
				// reminder into a model job or discard its private text.
				if in.Action == nil && t.Action == personalRemindAction {
					in.Action = &t.Action
				}
				if in.Text == nil && in.taskAction() == personalRemindAction && t.Action == personalRemindAction {
					in.Text = &t.Text
				}
				if t.Action != in.taskAction() && (t.Action == personalRemindAction || in.taskAction() == personalRemindAction) {
					return errPersonalInvalid // create a new task to change its kind
				}
				if err := in.check(); err != nil {
					return err
				}
				if in.Repeat.Kind == "event" && !u.Role.CanAdminister() {
					return errPersonalDenied
				}
				// 1.83 (AP G): the analysis task keeps its kind, and no other
				// task becomes one.
				if (in.Repeat.Kind == "monitor") != (t.Repeat.Kind == "monitor") {
					return errPersonalInvalid
				}
				if in.Repeat.Kind == "monitor" && !u.Role.CanAdminister() {
					return errPersonalDenied
				}
				t.On = in.On
				rescheduledOnce = in.Repeat.Kind == "once" &&
					(t.Repeat.Kind != "once" || in.Repeat.Start != t.Repeat.Start || !slices.Equal(in.Repeat.Times, t.Repeat.Times))
				if rescheduledOnce || in.Repeat.End != t.Repeat.End || in.Repeat.Kind != t.Repeat.Kind || in.Repeat.Start != t.Repeat.Start {
					t.Runs = 0 // a new repetition counts anew
				}
				t.Title, t.Prompt, t.Repeat = in.Title, in.Prompt, in.Repeat
				t.Action, t.Text = in.taskAction(), in.taskText()
				if in.Limits != nil {
					t.Limits = personalTaskLimitsOrNil(in.Limits)
				}
				if in.Allow != nil {
					t.Allow = *in.Allow
				}
				if in.WaitForApprovals != nil {
					t.WaitForApprovals = *in.WaitForApprovals
				}
				if t.Action == personalRemindAction {
					t.Allow, t.WaitForApprovals = nil, false
				}
				if in.Paused != nil {
					t.Paused = *in.Paused
				}
			}
			t.Next = personalTaskNext(*t, time.Now(), s.personalZone())
			if rescheduledOnce && t.Next.IsZero() {
				return errPersonalTaskPast
			}
			out = *t
			return nil
		}
		return errPersonalInvalid
	})
	personalRespond(w, out, err)
}

// personalRunTask starts a task now, once, without moving its plan.
func (s *Server) personalRunTask(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	id := r.PathValue("id")
	var out pa.Job
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		at := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == id })
		if at < 0 {
			return errPersonalMissing
		}
		j, err := s.personalTaskEnqueue(u, a, &a.Tasks[at], "now:"+strconv.FormatInt(time.Now().UnixNano(), 36), time.Time{}, "")
		out = j
		return err
	})
	personalRespond(w, out, err)
}

// personalTaskEnqueue puts one run of a task into the queue, in its chat.
func (s *Server) personalTaskEnqueue(u auth.User, a *personalAccount, t *pa.Task, mark string, at time.Time, reason string) (pa.Job, error) {
	if t.Action == personalRemindAction {
		return pa.Job{}, errPersonalInvalid // never use a model to deliver a reminder
	}
	now := time.Now().UTC()
	run := pa.RunRecord{ID: personalRunID(t.ID, mark), TaskID: t.ID, Trigger: personalTaskRunTrigger(mark), Attempt: 1, Queued: now, Status: "running", Mark: mark}
	for _, old := range a.RunRecords {
		if old.ID == run.ID {
			if j, err := a.find(old.JobID); err == nil {
				return *j, nil
			}
			return pa.Job{}, errPersonalConflict
		}
	}
	if a.activeTaskRun(t) {
		if run.Trigger != "manual" {
			run.Status, run.Error, run.Ended = "skipped", "task_busy", now
			a.recordTaskRun(run)
		}
		return pa.Job{}, errPersonalConflict
	}
	if len(a.RunRecords) >= personalRunsPerAccount && !slices.ContainsFunc(a.RunRecords, func(r pa.RunRecord) bool { return !r.Ended.IsZero() }) {
		return pa.Job{}, errPersonalFull
	}
	prompt := t.Prompt
	if reason != "" {
		prompt += "\n\n" + reason
	}
	j, err := s.personalTaskJob(u, a, t, "task:"+t.ID+":"+mark, at, prompt, "")
	if err != nil {
		return j, err
	}
	run.JobID, run.ChatID = j.ID, j.Request.ChatID
	a.recordTaskRun(run)
	return j, nil
}

// personalTaskJob queues the chat.ask job of a run (first try, retry or
// continuation) in the task's chat. resume is data for a continuation.
func (s *Server) personalTaskJob(u auth.User, a *personalAccount, t *pa.Task, requestID string, at time.Time, prompt, resume string) (pa.Job, error) {
	if t.ChatID != "" && !slices.ContainsFunc(a.Chats, func(c pa.Chat) bool { return c.ID == t.ChatID }) {
		t.ChatID = "" // the person deleted the chat: a new one
	}
	if t.ChatID == "" {
		t.ChatID = personalID()
		a.Chats = append(a.Chats, pa.Chat{ID: t.ChatID, Title: t.Title, Created: time.Now().UTC()})
	}
	req := pa.Request{Origin: a.TaskOrigins[t.ID], Tool: "chat.ask", Prompt: prompt, ChatID: t.ChatID, RequestID: requestID, RunAt: at}
	j, err := s.personalEnqueue(u, a, req, []string{"chat.ask"}, false)
	if err != nil {
		return j, err
	}
	if p := a.Plans[j.ID]; p != nil && resume != "" {
		p.Resume = resume
	}
	t.LastJob = j.ID
	return j, nil
}

// personalTaskLimitsOrNil: limits that are all defaults are no limits.
func personalTaskLimitsOrNil(l *pa.TaskLimits) *pa.TaskLimits {
	if l == nil || l.Minutes == 0 && l.Rounds == 0 && l.Calls == 0 && l.Retries == nil && len(l.Backoff) == 0 && l.PauseAfter == 0 {
		return nil
	}
	c := *l
	return &c
}

// personalTaskTick queues the runs that are due and moves each task to
// its next time. It writes only when something is due.
func (s *Server) personalTaskTick(u auth.User, now time.Time) error {
	return s.personalTaskTickWithReminder(u, now, s.personalSendReminder)
}

func (s *Server) personalTaskTickWithReminder(u auth.User, now time.Time, send func(auth.User, personalReminder) bool) error {
	due := false
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		for _, t := range a.Tasks {
			if at := personalScheduledDue(t); !at.IsZero() && !at.After(now) {
				due = true
			}
			if at := personalEscalationDue(t); !at.IsZero() && !at.After(now) {
				due = true // 1.83 (AP D): a paused task reminds every 6 hours
			}
		}
		if at := a.approvalDue(); !at.IsZero() && !at.After(now) {
			due = true // 1.83 (AP E.3): an approval expires or reminds
		}
		return nil
	}); err != nil || !due {
		return err
	}
	zone := s.personalZone()
	var reminders []personalReminder
	err := s.personalTxn(u, true, func(a *personalAccount) error {
		// 1.83 (AP E.3.2 (8)): expiry in the worker's tick, not only when
		// the page opens; also while paused (an expired one never runs).
		s.personalApprovalTick(a, now)
		if a.Settings.Paused {
			return nil // "Alle pausieren": the runs wait like every job
		}
		personalEscalationTick(a, now)
		for i := range a.Tasks {
			t := &a.Tasks[i]
			if at := personalScheduledDue(*t); at.IsZero() || at.After(now) {
				continue
			}
			if t.Action == personalRemindAction {
				if item, ok := personalClaimReminder(a, t, now, zone); ok {
					reminders = append(reminders, item)
				}
				continue
			}
			mark := strconv.FormatInt(t.Next.Unix(), 10)
			_, err := s.personalTaskEnqueue(u, a, t, mark, time.Time{}, "")
			switch {
			case errors.Is(err, errPersonalConflict), errors.Is(err, errPersonalFull):
				// 1.83 (Fehler 2, 3): busy or at the limit – this occurrence
				// is skipped and logged, it is no run (Runs, Last stay) and
				// the task goes on with its next time instead of pausing.
				if errors.Is(err, errPersonalFull) {
					at := time.Now().UTC()
					a.recordTaskRun(pa.RunRecord{ID: personalRunID(t.ID, mark), TaskID: t.ID, Trigger: "time", Attempt: 1,
						Queued: at, Ended: at, Status: "skipped", Error: "limit_reached"})
				}
				t.Next = personalTaskNext(*t, now, zone)
				continue
			case err != nil:
				// 1.83 (AP D.4): no silent pause any more. The occurrence is a
				// failed run with its reason; it is reported and counts
				// towards the pause after failures in a row (personalSettleRuns).
				why := "task_failed"
				if errors.Is(err, errPersonalDenied) {
					why = "permission_never" // chat.ask "Nie": the Agent may not answer
				}
				at := time.Now().UTC()
				a.recordTaskRun(pa.RunRecord{ID: personalRunID(t.ID, mark), TaskID: t.ID, Trigger: "time", Attempt: 1, Mark: mark,
					Queued: at, Ended: at, Status: "failed", Error: why})
				t.Next = personalTaskNext(*t, now, zone)
				continue
			}
			t.Last, t.Runs = t.Next, t.Runs+1
			t.Next = personalTaskNext(*t, now, zone)
		}
		return nil
	})
	if err != nil {
		return err // no side effects until the claim is persisted
	}
	var dispatchErr error
	for _, reminder := range reminders {
		dispatchErr = errors.Join(dispatchErr, s.personalReminderDispatch(u, reminder, send, now))
	}
	return dispatchErr
}
