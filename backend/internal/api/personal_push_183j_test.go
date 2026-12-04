package api

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

// 1.83 (AP J): Push nur über Web-Push plus Glocke, auch bei offenem
// Agent-Tab (Inhaber 03.12.2026).

// personalFakePush stands in for the push services: it records every
// message handed to the devices and answers with the given result.
type personalFakePush struct {
	mu     sync.Mutex
	got    []webpush.Message
	result *webpush.Delivery // nil: no device
}

func (f *personalFakePush) install(s *Server) {
	s.personal.sendPush = func(user string, msg webpush.Message, done func(webpush.Delivery)) int {
		f.mu.Lock()
		f.got = append(f.got, msg)
		r := f.result
		f.mu.Unlock()
		if r == nil {
			return 0
		}
		done(*r)
		return r.Devices
	}
}

func (f *personalFakePush) messages() []webpush.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]webpush.Message(nil), f.got...)
}

func (f *personalFakePush) tagged(prefix string) []webpush.Message {
	var out []webpush.Message
	for _, m := range f.messages() {
		if strings.HasPrefix(m.Tag, prefix) {
			out = append(out, m)
		}
	}
	return out
}

func personalFakeDevice() *personalFakePush {
	return &personalFakePush{result: &webpush.Delivery{Devices: 1, Delivered: 1}}
}

func personalBellCount(ts *testServer, user, kind string) int {
	n := 0
	for _, m := range ts.server.opts.Notify.MessagesFor(user) {
		if kind == "" || m.Kind == kind {
			n++
		}
	}
	return n
}

func personalReminderTask(t *testing.T, s *Server, u auth.User, due time.Time) {
	t.Helper()
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = append(a.Tasks, pa.Task{ID: "remind1", Action: personalRemindAction, Title: "Backups", Text: "Backups einrichten",
			Next: due, Repeat: pa.Repeat{Kind: "once", Start: due.Format(time.DateOnly), Times: []string{due.In(s.personalZone()).Format("15:04")}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Acceptance: with an Agent window in view, a reminder, an alarm, the
// bundle of approvals and the end of a headless run are pushed (and land in
// the bell of the owner); the answer of an interactive chat is not.
func TestPersonalPush183JWhileLooking(t *testing.T) {
	f := newPersonalRunFixture(t)
	s, u := f.ts.server, f.user
	fake := personalFakeDevice()
	fake.install(s)
	s.personalLook(personalKey(u), "w1", true, time.Now())
	if !s.personalLooking(personalKey(u), time.Now()) {
		t.Fatal("not looking")
	}
	// Reminder.
	due := f.clock.get().Add(-time.Second)
	personalReminderTask(t, s, u, due)
	if err := s.personalTaskTick(u, f.clock.get()); err != nil {
		t.Fatal(err)
	}
	if got := fake.tagged("personal-agent-remind-remind1"); len(got) != 1 || got[0].Body != "Backups einrichten" || !got[0].Urgent {
		t.Fatalf("reminder: %+v", fake.messages())
	}
	// Alarm (AP G will call it the same way).
	before := personalBellCount(f.ts, u.Name, "personal_agent_message")
	if !s.personalPush(u, personalPush{Kind: personalPushAlarm, Title: "Agent", Body: "Volume tank ist zu 95 % voll.", Link: "/agent", Tag: "personal-alarm-r1", High: true}) {
		t.Fatal("alarm not handed over")
	}
	if got := fake.tagged("personal-alarm-r1"); len(got) != 1 || got[0].Severity != "error" || !got[0].Urgent {
		t.Fatalf("alarm: %+v", got)
	}
	if personalBellCount(f.ts, u.Name, "personal_agent_message") != before+1 {
		t.Fatal("alarm without the bell of the owner")
	}
	// The end of a headless run: its result.
	f.model.add(personalRunReply{body: personalTextReply("Alles in Ordnung.")})
	task := f.task(t, nil)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, s)
	if got := fake.tagged("personal-task-" + task.ID); len(got) != 1 || !strings.Contains(got[0].Body, "Postfach prüfen") || !strings.Contains(got[0].Body, "abgeschlossen") {
		t.Fatalf("result of the run: %+v", fake.messages())
	}
	// The answer of an interactive chat the person is looking at: nothing.
	bell := personalBellCount(f.ts, u.Name, "")
	pushed := len(fake.messages())
	job := personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{Tool: "agent.example", RequestID: "chat-1"})
	workOne(t, s)
	if got := personalHTTP[pa.Job](t, f.ts, f.ts.client, "GET", "/jobs/"+job.ID, nil); got.Status != "done" {
		t.Fatalf("chat job: %s", got.Status)
	}
	if len(fake.messages()) != pushed || personalBellCount(f.ts, u.Name, "") != bell {
		t.Fatalf("the chat answer in view made a message: %+v", fake.messages()[pushed:])
	}
	// Without the window it does (1.39).
	s.personalLook(personalKey(u), "w1", false, time.Now())
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{Tool: "agent.example", RequestID: "chat-2"})
	workOne(t, s)
	if len(fake.messages()) != pushed+1 || personalBellCount(f.ts, u.Name, "personal_agent_done") == 0 {
		t.Fatalf("chat answer without a window: %+v", fake.messages()[pushed:])
	}
	// The open window shows reminders, alarms, approvals and failures.
	var st struct {
		Notices []personalDelivery `json:"notices"`
	}
	resp, data := f.ts.do(f.ts.client, "GET", personalBase+"/state", nil)
	if resp.StatusCode != 200 || json.Unmarshal(data, &st) != nil {
		t.Fatalf("state: %d %s", resp.StatusCode, data)
	}
	kinds := map[string]int{}
	for _, n := range st.Notices {
		kinds[n.Kind]++
	}
	if kinds[personalPushReminder] != 1 || kinds[personalPushAlarm] != 1 || kinds[personalPushResult] != 0 || kinds[personalPushChat] != 0 {
		t.Fatalf("banners: %+v", st.Notices)
	}
}

// Acceptance: the bundle of approvals goes out while the person looks, one
// per run, without what the action is about (no subject, no recipient);
// with "Inhalt im Push zeigen" it names it. notify_me after reading mail
// sends no mail text either.
func TestPersonalPush183JApprovalsWithoutContent(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	s, u := f.ts.server, f.user
	fake := personalFakeDevice()
	fake.install(s)
	s.personalLook(personalKey(u), "w1", true, time.Now())
	task := f.mailTask(t, nil)
	run := f.firstRun(t, task)
	bundle := fake.tagged("personal-approvals-" + run.ID)
	if len(bundle) != 1 || !bundle[0].Approval || !strings.Contains(bundle[0].Body, "Mails beantworten") || !strings.Contains(bundle[0].Body, "1 Aktion wartet") {
		t.Fatalf("bundle: %+v", fake.messages())
	}
	message := fake.tagged("personal-agent-message")
	if len(message) != 1 {
		t.Fatalf("notify_me: %+v", fake.messages())
	}
	for _, m := range append(bundle, message...) {
		for _, secret := range []string{"Termin", "anna@", "Anna", "Freitag", "Postfach gelesen"} {
			if strings.Contains(m.Body, secret) {
				t.Fatalf("content %q in the push: %q", secret, m.Body)
			}
		}
	}
	for _, m := range s.opts.Notify.MessagesFor(u.Name) {
		if strings.Contains(m.Text, "Termin") || strings.Contains(m.Text, "Postfach gelesen") {
			t.Fatalf("content in the bell: %q", m.Text)
		}
	}
	// A second pass decides nothing new: one bundle per run.
	f.work(t)
	if n := len(fake.tagged("personal-approvals-" + run.ID)); n != 1 {
		t.Fatalf("bundles of one run: %d", n)
	}
	// With "Inhalt im Push zeigen" the bundle names the action.
	on := true
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"notifications": map[string]any{"result": true, "blocker": true, "approval": true, "showContent": on}})
	var p personalPush
	_ = s.personalTxn(u, false, func(a *personalAccount) error {
		r := a.RunRecords[0]
		r.Notified = time.Time{}
		a.outbox = nil
		s.personalApprovalBundle(a, &r)
		p = a.outbox[0]
		return nil
	})
	if !strings.Contains(p.Body, "Termin") && !strings.Contains(p.Body, "anna") {
		t.Fatalf("with content: %q", p.Body)
	}
}

// Acceptance: the daily limit of notify_me (and the 3 per answer).
func TestPersonalPush183JDailyLimit(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	fake := personalFakeDevice()
	fake.install(s)
	owner, _ := ts.users.Get("alex")
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"notifications": map[string]any{"result": true, "blocker": true, "approval": true, "daily": 4}})
	sent := 0
	for i := range 3 {
		st := &personalTurnState{}
		for j := range 2 {
			out := s.personalNotifyMe(owner, st, pa.Request{ChatID: "c1"}, json.RawMessage(`{"text":"Meldung `+string(rune('a'+i))+string(rune('a'+j))+` ist wichtig."}`))
			if strings.Contains(out, `"ok":true`) {
				sent++
			} else if !strings.Contains(out, "Tageslimit") {
				t.Fatalf("message %d/%d: %s", i, j, out)
			}
		}
	}
	if sent != 4 || len(fake.messages()) != 4 {
		t.Fatalf("sent %d, pushed %d, want 4", sent, len(fake.messages()))
	}
	state := personalHTTP[struct {
		NotifyMe struct{ Used, Limit int } `json:"notifyMe"`
	}](t, ts, ts.client, "GET", "/notify-state", nil)
	if state.NotifyMe.Used != 4 || state.NotifyMe.Limit != 4 {
		t.Fatalf("notify-state: %+v", state)
	}
	// The default is 20.
	if personalNotifyDailyOf(pa.NoticePrefs{}) != 20 {
		t.Fatal("default daily limit")
	}
}

// Acceptance: quiet hours hold back only the push of results (the bell
// keeps them); failures, approvals, reminders and alarms go out.
func TestPersonalPush183JQuietHours(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	fake := personalFakeDevice()
	fake.install(s)
	owner, _ := ts.users.Get("alex")
	for _, kind := range []string{personalPushResult, personalPushMessage, personalPushFailure, personalPushApproval, personalPushReminder, personalPushAlarm} {
		s.personalPush(owner, personalPush{Kind: kind, Title: "Agent", Body: kind, Link: "/agent", Tag: "personal-q-" + kind, Quiet: true})
	}
	got := map[string]bool{}
	for _, m := range fake.messages() {
		got[m.Body] = true
	}
	if got[personalPushResult] || got[personalPushMessage] || !got[personalPushFailure] || !got[personalPushApproval] || !got[personalPushReminder] || !got[personalPushAlarm] {
		t.Fatalf("pushed in quiet hours: %v", got)
	}
	if personalBellCount(ts, owner.Name, "") != 6 {
		t.Fatalf("bell: %d entries, want 6", personalBellCount(ts, owner.Name, ""))
	}
	deliveries := s.personalDeliveries(personalKey(owner))
	if deliveries[len(deliveries)-1].Status != "quiet" {
		t.Fatalf("delivery of the held back result: %+v", deliveries[len(deliveries)-1])
	}
	// The decision of a result reads the person's quiet hours. An account
	// of an older version (without the section) keeps its rules when only
	// the quiet hours are saved.
	_ = s.personalTxn(owner, true, func(a *personalAccount) error { a.Settings.Unattended = nil; return nil })
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"unattended": map[string]any{"quietHours": map[string]string{"from": "00:00", "to": "23:59"}}})
	_ = s.personalTxn(owner, false, func(a *personalAccount) error {
		if a.Settings.Unattended == nil || len(a.Settings.Unattended.Classes) != 0 || a.Settings.Unattended.QuietHours == nil {
			t.Fatalf("quiet hours alone changed the rules of the account: %+v", a.Settings.Unattended)
		}
		if personalUnattendedOf(a.Settings).Saved {
			t.Fatal("quiet hours alone count as a saved section")
		}
		s.personal.clock = func() time.Time { return time.Date(2027, 1, 5, 12, 0, 0, 0, s.personalZone()) }
		defer func() { s.personal.clock = nil }()
		if !s.personalQuietNow(a) {
			t.Fatal("quiet hours not read")
		}
		return nil
	})
}

// Quiet hours over midnight and on the days the clock changes (Berlin).
func TestPersonalQuietAt183J(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data")
	}
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, zone) }
	night := &pa.QuietHours{From: "22:00", To: "07:00"}
	for _, c := range []struct {
		q    *pa.QuietHours
		at   time.Time
		want bool
	}{
		{night, at(2027, 1, 5, 21, 59), false},
		{night, at(2027, 1, 5, 22, 0), true},
		{night, at(2027, 1, 6, 3, 0), true},
		{night, at(2027, 1, 6, 6, 59), true},
		{night, at(2027, 1, 6, 7, 0), false},
		{&pa.QuietHours{From: "08:00", To: "12:00"}, at(2027, 1, 6, 12, 0), false},
		{&pa.QuietHours{From: "08:00", To: "12:00"}, at(2027, 1, 6, 8, 0), true},
		// 28.03.2027: 02:00 → 03:00. 01:30 + 1 h is 03:30 on the wall.
		{&pa.QuietHours{From: "01:00", To: "03:15"}, at(2027, 3, 28, 1, 30), true},
		{&pa.QuietHours{From: "01:00", To: "03:15"}, at(2027, 3, 28, 1, 30).Add(time.Hour), false},
		{&pa.QuietHours{From: "01:00", To: "03:15"}, at(2027, 3, 28, 1, 30).Add(30 * time.Minute), true},
		{night, at(2027, 3, 28, 1, 30).Add(5 * time.Hour), false}, // 07:30 summer time
		// 31.10.2027: 03:00 → 02:00; 02:30 comes twice, both quiet.
		{&pa.QuietHours{From: "02:00", To: "03:00"}, time.Date(2027, 10, 31, 0, 30, 0, 0, time.UTC), true},
		{&pa.QuietHours{From: "02:00", To: "03:00"}, time.Date(2027, 10, 31, 1, 30, 0, 0, time.UTC), true},
		{&pa.QuietHours{From: "02:00", To: "03:00"}, time.Date(2027, 10, 31, 2, 0, 0, 0, time.UTC), false}, // 03:00 winter time
		{nil, at(2027, 1, 6, 3, 0), false},
		{&pa.QuietHours{From: "25:00", To: "07:00"}, at(2027, 1, 6, 3, 0), false},
	} {
		if got := personalQuietAt(c.q, c.at, zone); got != c.want {
			t.Errorf("%+v at %s: %v, want %v", c.q, c.at.In(zone), got, c.want)
		}
	}
}

// Acceptance: a reminder with the switch "Erinnerungen" off makes no push
// and no bell; the receipt says so. Switches left out by an older page
// keep their value; defaults are not stored.
func TestPersonalPush183JReminderOff(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	fake := personalFakeDevice()
	fake.install(s)
	owner, _ := ts.users.Get("alex")
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"notifications": map[string]any{"result": true, "blocker": true, "approval": true, "reminder": false}})
	// An older page sends the three switches of before only.
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"notifications": map[string]any{"result": true, "blocker": false, "approval": true}})
	_ = s.personalTxn(owner, false, func(a *personalAccount) error {
		n := a.Settings.Notifications
		if n.Reminder == nil || *n.Reminder || n.Alarm != nil || n.ShowContent != nil || n.Daily != 0 || n.Blocker {
			t.Fatalf("switches: %+v", n)
		}
		return nil
	})
	due := time.Now().Add(-time.Second)
	personalReminderTask(t, s, owner, due)
	bell := personalBellCount(ts, owner.Name, "")
	if err := s.personalTaskTick(owner, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(fake.messages()) != 0 || personalBellCount(ts, owner.Name, "") != bell {
		t.Fatalf("a reminder with its switch off: %+v", fake.messages())
	}
	_ = s.personalTxn(owner, false, func(a *personalAccount) error {
		task := a.Tasks[len(a.Tasks)-1]
		if task.LastReminder == nil || task.LastReminder.Status != "muted" {
			t.Fatalf("receipt: %+v", task.LastReminder)
		}
		r := a.RunRecords[len(a.RunRecords)-1]
		if r.Status != "skipped" || r.Error != "notice_off" {
			t.Fatalf("run: %+v", r)
		}
		return nil
	})
}

// Acceptance: without a registered device the run's protocol notes it and
// the bell keeps the message; a failed delivery is shown as such.
func TestPersonalPush183JNoDevice(t *testing.T) {
	ts := personalFixture(t)
	s := ts.server
	owner, _ := ts.users.Get("alex")
	fake := &personalFakePush{} // no device
	fake.install(s)
	due := time.Now().Add(-time.Second)
	personalReminderTask(t, s, owner, due)
	bell := personalBellCount(ts, owner.Name, "personal_agent_reminder")
	if err := s.personalTaskTick(owner, time.Now()); err != nil {
		t.Fatal(err)
	}
	if personalBellCount(ts, owner.Name, "personal_agent_reminder") != bell+1 {
		t.Fatal("the bell lost the reminder")
	}
	var runID string
	_ = s.personalTxn(owner, false, func(a *personalAccount) error {
		runID = a.RunRecords[len(a.RunRecords)-1].ID
		return nil
	})
	detail := personalHTTP[personalRunDetail](t, ts, ts.client, "GET", "/tasks/remind1/runs/"+runID, nil)
	if len(detail.Notices) != 1 || detail.Notices[0].Status != "no_devices" || detail.Notices[0].Kind != personalPushReminder {
		t.Fatalf("protocol: %+v", detail.Notices)
	}
	type state struct {
		Deliveries []personalDelivery `json:"deliveries"`
		Devices    int                `json:"devices"`
	}
	if got := personalHTTP[state](t, ts, ts.client, "GET", "/notify-state", nil); len(got.Deliveries) != 1 || got.Deliveries[0].Status != "no_devices" || !got.Deliveries[0].Bell {
		t.Fatalf("notify-state: %+v", got)
	}
	// A push service that fails: "letzte Zustellung fehlgeschlagen".
	fake.result = &webpush.Delivery{Devices: 1, Failed: 1, Error: "webpush: push.example answered 500"}
	s.personalPush(owner, personalPush{Kind: personalPushFailure, Title: "Agent", Body: "x", Tag: "personal-task-t", High: true})
	if got := personalHTTP[state](t, ts, ts.client, "GET", "/notify-state", nil); got.Deliveries[0].Status != "failed" || !strings.Contains(got.Deliveries[0].Error, "500") {
		t.Fatalf("failed delivery: %+v", got.Deliveries[0])
	}
}
