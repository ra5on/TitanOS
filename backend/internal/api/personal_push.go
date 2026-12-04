package api

import (
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

// 1.83 (AP J): every message of the personal Agent goes through one
// function, personalPush: reminders, alarms, the bundle of approvals,
// failures and pauses of tasks, the final report of a run without the
// person, notify_me and the notices about jobs.
//
// Owner 03.12.2026: "Push darf nicht unterdrückt werden, wenn der
// Agent-Tab offen ist, plus Glocke". This makes the decision of
// 28.11.2026 (1.39/1.42: "Ich hatte die ganze Zeit den Agent offen, aber
// trotzdem legt er mir … Benachrichtigungen an") more precise without
// taking it back: only a notice about the answer of an interactive chat
// (done, waiting, failed) and a notify_me written in such a chat are held
// back while an Agent window of the account is in view – the person sees
// that answer in the window, it is no message. Everything else (reminder,
// alarm, approval, failure, result of a run without the person) always
// goes out as push, with the bell for owners and administrators, also
// while the Agent is open; the open window shows it as a banner as well.
//
// Switches (Einstellungen › Mitteilungen): result, blocker (failures) and
// approval as before, reminder and alarm (on), showContent (off). Never a
// silent pause: the bundle of approvals and "Auftrag … pausiert" go out
// whatever the switches say. Quiet hours (Unattended.QuietHours, zone of
// the NAS) hold back only the push of results and of notify_me; the bell
// keeps them. Texts are short, in the person's language, and carry no
// content of mails or other foreign data unless showContent is on.
const (
	personalPushReminder = "reminder"
	personalPushAlarm    = "alarm"
	personalPushApproval = "approval"
	personalPushFailure  = "failure"
	personalPushResult   = "result"
	personalPushMessage  = "message" // notify_me
	personalPushChat     = "chat"    // the answer of an interactive chat
)

const (
	personalNotifyDaily    = 20  // notify_me per day by default (AP K uses it)
	personalNotifyDailyMax = 100 // the highest a person can set
	personalNotifyKeep     = 20  // deliveries kept per account (RAM)
	personalBannerAge      = 24 * time.Hour
	personalBannerMax      = 10
	personalRunNotesMax    = 20
)

// personalPush is one message of the Agent: decided inside a write (the
// outbox of runs, approvals, notices of jobs) or by a reminder or
// notify_me, and sent by s.personalPush.
type personalPush struct {
	user        auth.User
	Kind        string // reminder, alarm, approval, failure, result, message, chat
	Title, Body string
	Link, Tag   string
	// RunID is the run whose protocol notes what became of the push.
	RunID string
	// Chat: about an interactive chat (held back while the person looks);
	// Status the job's status for the wording of the bell (done, waiting,
	// failed).
	Chat   bool
	Status string
	// Quiet: the person's quiet hours hold now (decided with the text).
	Quiet bool
	// High is the severity "high": the push service delivers at once and
	// a device that takes only important messages gets it.
	High bool
}

// personalDelivery is what became of one message (RAM only, 20 per
// account; Einstellungen › Mitteilungen and the banner of the window).
type personalDelivery struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	Body  string    `json:"body"`
	Link  string    `json:"link,omitempty"`
	// Status: pending (handed to the push services), sent, partial,
	// failed, gone (every device was unknown to its service and removed),
	// no_devices, quiet (held back by the quiet hours), bell (bell only).
	Status    string `json:"status"`
	Bell      bool   `json:"bell,omitempty"`
	Devices   int    `json:"devices,omitempty"`
	Delivered int    `json:"delivered,omitempty"`
	Error     string `json:"error,omitempty"`
	chat      bool
}

// personalRunNote is one note in the protocol of a run (its journal).
type personalRunNote struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	Status string    `json:"status"`
	Error  string    `json:"error,omitempty"`
}

// personalPushOn tells whether the switch of a kind is on.
func personalPushOn(n pa.NoticePrefs, kind string) bool {
	switch kind {
	case personalPushReminder:
		return n.Reminder == nil || *n.Reminder
	case personalPushAlarm:
		return n.Alarm == nil || *n.Alarm
	case personalPushResult:
		return n.Result
	case personalPushFailure:
		return n.Blocker
	case personalPushApproval:
		return n.Approval
	}
	return true
}

func personalShowContent(n pa.NoticePrefs) bool { return n.ShowContent != nil && *n.ShowContent }

func personalNotifyDailyOf(n pa.NoticePrefs) int {
	if n.Daily >= 1 && n.Daily <= personalNotifyDailyMax {
		return n.Daily
	}
	return personalNotifyDaily
}

// personalQuietAt tells whether now lies in the quiet hours q, read on the
// wall clock of zone; a span over midnight (22:00–07:00) works, and so do
// the days the clock is put forward or back.
func personalQuietAt(q *pa.QuietHours, now time.Time, zone *time.Location) bool {
	if q == nil || !personalClockOK(q.From) || !personalClockOK(q.To) || q.From == q.To {
		return false
	}
	minutes := func(v string) int {
		h, _ := strconv.Atoi(v[:2])
		m, _ := strconv.Atoi(v[3:])
		return h*60 + m
	}
	wall := now.In(zone)
	m, from, to := wall.Hour()*60+wall.Minute(), minutes(q.From), minutes(q.To)
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// personalQuietNow: the account's quiet hours hold now.
func (s *Server) personalQuietNow(a *personalAccount) bool {
	return personalQuietAt(personalUnattendedOf(a.Settings).QuietHours, s.personalNow(), s.personalZone())
}

// personalAccountEnglish: the language the person chose, else that of text.
func personalAccountEnglish(a *personalAccount, text string) bool {
	if p := a.Settings.Profile; p != nil && p.Language != "" {
		return p.Language == "en"
	}
	return personalEnglishOf(text)
}

// personalPush sends one message: push to the account's devices and the
// bell for owners and administrators. It tells whether the message was
// handed to a channel (the bell, or the push service of the NAS).
func (s *Server) personalPush(u auth.User, p personalPush) bool {
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled || personalKey(current) != personalKey(u) {
		return false
	}
	p.user = current
	if s.personal.onPush != nil {
		s.personal.onPush(p) // tests: every message decided
	}
	key := personalKey(current)
	if p.Chat && s.personalLooking(key, time.Now()) {
		return false // 1.42: the open window shows this answer itself
	}
	d := personalDelivery{ID: personalID()[:16], At: time.Now().UTC(), Kind: p.Kind, Title: p.Title, Body: p.Body, Link: p.Link, chat: p.Chat}
	if s.opts.Notify != nil && current.Role.CanAdminister() {
		kind, subject := "personal_agent_message", p.Body
		switch {
		case p.Kind == personalPushReminder:
			kind = "personal_agent_reminder"
		case p.Chat && p.Status != "":
			kind, subject = "personal_agent_"+p.Status, ""
		}
		s.opts.Notify.NotifyTo(notify.Info, kind, subject, []notify.Target{{User: current.Name, Bell: true}}, false, notify.About{Ref: "agent", Link: p.Link})
		d.Bell = true
	}
	handed := d.Bell
	switch {
	case p.Quiet && (p.Kind == personalPushResult || p.Kind == personalPushMessage):
		d.Status, handed = "quiet", true // held back on purpose, not lost
	case s.opts.WebPush == nil && s.personal.sendPush == nil:
		d.Status = "bell"
	default:
		handed = true
		msg := webpush.Message{Title: p.Title, Body: p.Body, URL: p.Link, Tag: p.Tag, Urgent: p.High, Approval: p.Kind == personalPushApproval}
		if p.High && (p.Kind == personalPushFailure || p.Kind == personalPushAlarm) {
			msg.Severity = "error"
		}
		// Recorded before the devices answer: the report finds the entry.
		d.Status = "pending"
		s.personalDeliveryAdd(key, d)
		id, run := d.ID, p.RunID
		n := s.personalSendDevices(current.Name, msg, func(r webpush.Delivery) {
			if status := s.personalDelivered(key, id, r); status != "sent" {
				s.personalRunNoteAdd(current, run, personalRunNote{At: time.Now().UTC(), Kind: p.Kind, Status: status, Error: r.Error})
			}
		})
		if n > 0 {
			s.personalDeliveryUpdate(key, id, func(e *personalDelivery) {
				if e.Status == "pending" {
					e.Devices = n
				}
			})
			return handed
		}
		s.personalDeliveryUpdate(key, id, func(e *personalDelivery) { e.Status = "no_devices" })
		s.personalRunNoteAdd(current, run, personalRunNote{At: d.At, Kind: p.Kind, Status: "no_devices"})
		return handed
	}
	s.personalDeliveryAdd(key, d)
	if d.Status == "quiet" {
		s.personalRunNoteAdd(current, p.RunID, personalRunNote{At: d.At, Kind: p.Kind, Status: "quiet"})
	}
	return handed
}

// personalSendDevices hands a message to the push services (tests replace
// it with s.personal.sendPush).
func (s *Server) personalSendDevices(user string, msg webpush.Message, done func(webpush.Delivery)) int {
	if s.personal.sendPush != nil {
		return s.personal.sendPush(user, msg, done)
	}
	return s.opts.WebPush.SendToReport(user, msg, done)
}

func (s *Server) personalDeliveryAdd(key string, d personalDelivery) {
	rt := &s.personal
	rt.notifyMu.Lock()
	defer rt.notifyMu.Unlock()
	if rt.notifyLog == nil {
		rt.notifyLog = map[string][]personalDelivery{}
	}
	list := append(rt.notifyLog[key], d)
	if len(list) > personalNotifyKeep {
		list = slices.Clone(list[len(list)-personalNotifyKeep:])
	}
	rt.notifyLog[key] = list
}

func (s *Server) personalDeliveryUpdate(key, id string, fn func(*personalDelivery)) {
	rt := &s.personal
	rt.notifyMu.Lock()
	defer rt.notifyMu.Unlock()
	for i := range rt.notifyLog[key] {
		if rt.notifyLog[key][i].ID == id {
			fn(&rt.notifyLog[key][i])
		}
	}
}

// personalDelivered keeps the answer of the push services; returns the status.
func (s *Server) personalDelivered(key, id string, r webpush.Delivery) string {
	status := "sent"
	switch {
	case r.Delivered == r.Devices:
	case r.Delivered > 0:
		status = "partial"
	case r.Failed > 0:
		status = "failed"
	default:
		status = "gone"
	}
	s.personalDeliveryUpdate(key, id, func(e *personalDelivery) {
		e.Status, e.Devices, e.Delivered, e.Error = status, r.Devices, r.Delivered, personalLimitText(r.Error, 200)
	})
	return status
}

// personalDeliveries are the deliveries of an account, newest first.
func (s *Server) personalDeliveries(key string) []personalDelivery {
	rt := &s.personal
	rt.notifyMu.Lock()
	defer rt.notifyMu.Unlock()
	out := slices.Clone(rt.notifyLog[key])
	slices.Reverse(out)
	return out
}

// personalBanners are what the open Agent window shows as a banner until
// the person acknowledges it: reminders, alarms, approvals and failures of
// the last 24 hours.
func (s *Server) personalBanners(key string, now time.Time) []personalDelivery {
	out := []personalDelivery{}
	for _, d := range s.personalDeliveries(key) {
		switch d.Kind {
		case personalPushReminder, personalPushAlarm, personalPushApproval, personalPushFailure:
		default:
			continue
		}
		if d.chat || now.Sub(d.At) > personalBannerAge || len(out) == personalBannerMax {
			continue
		}
		d.Error, d.Devices, d.Delivered = "", 0, 0
		out = append(out, d)
	}
	return out
}

// personalNotifyCount takes one message of notify_me from today's budget
// of the account (RAM; a restart begins the day anew). False: used up.
func (s *Server) personalNotifyCount(key string, limit int, now time.Time) bool {
	day := now.In(s.personalZone()).Format(time.DateOnly)
	rt := &s.personal
	rt.notifyMu.Lock()
	defer rt.notifyMu.Unlock()
	if rt.notifyDay == nil {
		rt.notifyDay = map[string]personalNotifyDay{}
	}
	c := rt.notifyDay[key]
	if c.Day != day {
		c = personalNotifyDay{Day: day}
	}
	if c.N >= limit {
		rt.notifyDay[key] = c
		return false
	}
	c.N++
	rt.notifyDay[key] = c
	return true
}

func (s *Server) personalNotifyUsed(key string, now time.Time) int {
	day := now.In(s.personalZone()).Format(time.DateOnly)
	rt := &s.personal
	rt.notifyMu.Lock()
	defer rt.notifyMu.Unlock()
	if c := rt.notifyDay[key]; c.Day == day {
		return c.N
	}
	return 0
}

// personalNotifyDay counts the messages of notify_me of one day.
type personalNotifyDay struct {
	Day string
	N   int
}

// personalRunNoteAdd notes in the protocol of a run what became of a push
// that did not reach a device (no device, failed, quiet hours). Only when
// something is sent, never in a cycle.
func (s *Server) personalRunNoteAdd(u auth.User, runID string, note personalRunNote) {
	if runID == "" || !personalRunFileOK(runID) {
		return
	}
	_ = s.personalTxnRoot(u, false, func(root *os.Root, a *personalAccount) error {
		i := slices.IndexFunc(a.RunRecords, func(r pa.RunRecord) bool { return r.ID == runID })
		if i < 0 {
			return errPersonalMissing
		}
		return personalRunJournalNote(root, personalKey(u), a.RunRecords[i], note)
	})
}

// personalNotifyState is GET …/notify-state: the last deliveries of the
// account, its devices for messages of the Agent and today's notify_me.
func (s *Server) personalNotifyState(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var prefs pa.NoticePrefs
	if err := s.personalTxn(u, false, func(a *personalAccount) error { prefs = a.Settings.Notifications; return nil }); err != nil {
		personalRespond(w, nil, err)
		return
	}
	devices := 0
	if s.opts.WebPush != nil {
		for _, d := range s.opts.WebPush.Devices(u.Name) {
			if !slices.Contains(d.Off, webpush.KindAgent) {
				devices++
			}
		}
	}
	key := personalKey(u)
	out := struct {
		Deliveries []personalDelivery `json:"deliveries"`
		Devices    int                `json:"devices"`
		NotifyMe   struct {
			Used  int `json:"used"`
			Limit int `json:"limit"`
		} `json:"notifyMe"`
	}{Deliveries: s.personalDeliveries(key), Devices: devices}
	out.NotifyMe.Used, out.NotifyMe.Limit = s.personalNotifyUsed(key, time.Now()), personalNotifyDailyOf(prefs)
	personalRespond(w, out, nil)
}

// ---------- texts ----------

// personalTaskOfRun is the task of a run (nil: none any more).
func (a *personalAccount) personalTaskOfRun(r *pa.RunRecord) *pa.Task {
	if r == nil {
		return nil
	}
	if i := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == r.TaskID }); i >= 0 {
		return &a.Tasks[i]
	}
	return nil
}

// personalJobPush is the message about a job that finished, waits or
// failed; inside the write that decided it. ok false: no message (its
// switch is off).
func (s *Server) personalJobPush(a *personalAccount, j *pa.Job, status string) (personalPush, bool) {
	p := personalPush{Title: "Agent", Link: "/agent?job=" + j.ID, Tag: "personal-agent-" + j.ID, Status: status}
	if !a.isTaskJob(j) {
		// An interactive chat: the notice of its answer.
		english := personalAccountEnglish(a, j.Request.Prompt)
		p.Kind, p.Chat = personalPushChat, true
		switch status {
		case "waiting":
			p.Body = pick(english, "Ein Auftrag benötigt deine Freigabe.", "A task needs your approval.")
		case "failed":
			p.Body = pick(english, "Ein Auftrag benötigt deine Aufmerksamkeit.", "A task needs your attention.")
		default:
			p.Body = pick(english, "Ein Auftrag hat ein Ergebnis.", "A task has a result.")
		}
		switchOn := map[string]bool{"done": a.Settings.Notifications.Result, "failed": a.Settings.Notifications.Blocker, "waiting": a.Settings.Notifications.Approval}
		return p, switchOn[status]
	}
	// A job of a run without the person.
	run := a.personalRunForJob(j.ID)
	t := a.personalTaskOfRun(run)
	title, english := s.personal.tools[j.Request.Tool].Title, personalAccountEnglish(a, j.Request.Prompt)
	if t != nil {
		title, english = t.Title, personalTaskEnglish(a, t)
		p.Link, p.Tag = "/agent?task="+t.ID, "personal-task-"+t.ID
	}
	if run != nil {
		p.RunID = run.ID
	}
	show := personalShowContent(a.Settings.Notifications)
	switch status {
	case "waiting":
		p.Kind, p.High = personalPushApproval, true
		p.Body = personalApprovalHead(title, english) + personalApprovalCount(1, english) + "."
	case "failed":
		p.Kind, p.High = personalPushFailure, true
		p.Body = pick(english, "Auftrag „"+title+"“ benötigt deine Aufmerksamkeit.", "Task “"+title+"” needs your attention.")
	default:
		p.Kind = personalPushResult
		p.Body = pick(english, "Auftrag „"+title+"“ abgeschlossen", "Task “"+title+"” finished")
		if j.Parent != "" {
			// A step that came of the run, not the run itself.
			p.Body = pick(english, "Auftrag „"+title+"“: ein Schritt hat ein Ergebnis", "Task “"+title+"”: a step has a result")
		}
		if show && j.Result != nil && j.Result.Text != "" {
			p.Body += ": " + personalLimitText(personalRunScrub(j.Result.Text), 200)
		} else {
			p.Body += "."
		}
		p.Quiet = s.personalQuietNow(a)
	}
	return p, personalPushOn(a.Settings.Notifications, p.Kind)
}

// personalApprovalHead names the task a message about approvals is about.
func personalApprovalHead(title string, english bool) string {
	if title == "" {
		return ""
	}
	return pick(english, "Auftrag „"+title+"“: ", "Task “"+title+"”: ")
}
