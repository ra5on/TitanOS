package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/webpush"
)

func TestPersonalTimedReminderNoChatOrModel183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Settings.Rights["chat.ask"] = pa.Never
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	zone := s.personalZone()
	in := map[string]any{"action": "remind", "title": "Werkstatt", "text": "Backups einrichten",
		"repeat": map[string]any{"kind": "once", "times": []string{"20:25"},
			"start": time.Now().In(zone).AddDate(0, 0, 1).Format(time.DateOnly)}}
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", in)
	if task.Action != "remind" || task.Text != "Backups einrichten" ||
		task.Next.In(zone).Format("15:04") != "20:25" || strings.Contains(task.Prompt, task.Text) {
		t.Fatalf("unsafe or incorrect schedule: %+v", task)
	}
	in["text"] = "mein Passwort 012345"
	if got := personalStatus(t, ts, ts.client, "POST", "/tasks", in); got != http.StatusBadRequest {
		t.Fatalf("secret text: HTTP %d", got)
	}
	if got := personalStatus(t, ts, ts.client, "POST", "/tasks/"+task.ID+"/run", nil); got != http.StatusBadRequest {
		t.Fatalf("reminder must not use legacy model run: HTTP %d", got)
	}
	s.opts.Notify = notify.NewManager(s.opts.Store)
	s.personalLook(personalKey(u), "test-window", true, time.Now())
	if !s.personalLooking(personalKey(u), time.Now()) || !u.Role.CanAdminister() {
		t.Fatal("test needs a visible window and admin bell")
	}

	count := 0
	send := func(target auth.User, item personalReminder) bool {
		count++
		if target.Name != u.Name || item.Text != task.Text || item.Link != "/agent?task="+task.ID ||
			item.Tag != fmt.Sprintf("personal-agent-remind-%s-%d", task.ID, task.Next.Unix()) {
			t.Fatalf("wrong submission: %s %+v", target.Name, item)
		}
		// Taking the same store lock here also checks that submission
		// happens after persistence, outside the transaction.
		if err := s.personalTxn(u, false, func(a *personalAccount) error {
			row := personalCurrentReminder(a, item)
			if row == nil || !row.Next.IsZero() || len(a.Jobs) != 0 || len(a.Chats) != 0 {
				return fmt.Errorf("must advance and claim without a model: row=%+v", row)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return s.personalSendReminder(target, item)
	}
	for i := 0; i < 2; i++ {
		if err := s.personalTaskTickWithReminder(u, task.Next.Add(time.Second), send); err != nil {
			t.Fatal(err)
		}
	}
	rows := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	if count != 1 || len(rows) != 1 || !rows[0].Next.IsZero() || rows[0].LastReminder == nil ||
		rows[0].LastReminder.Status != "submitted" || rows[0].LastReminder.Submitted.IsZero() {
		t.Fatalf("submissions=%d tasks=%+v", count, rows)
	}
	got := s.opts.Notify.MessagesFor(u.Name)
	if len(got) != 1 || got[0].Kind != "personal_agent_reminder" || got[0].Text != task.Text ||
		len(s.opts.Notify.MessagesFor("someone-else")) != 0 {
		t.Fatalf("incorrect bell delivery: %+v", got)
	}
}

func TestPersonalTimedReminderCatchup183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	now := time.Now().UTC().Truncate(time.Second)
	makeTask := func(id string, offset time.Duration) pa.Task {
		due := now.Add(offset)
		return pa.Task{ID: id, Action: personalRemindAction, Text: "Backups einrichten", Next: due,
			Repeat: pa.Repeat{Kind: "once", Start: due.Format(time.DateOnly), Times: []string{due.Format("15:04")}}}
	}
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{makeTask("recent", -12*time.Hour), makeTask("old", -12*time.Hour-time.Second),
			makeTask("crash", -time.Hour)}
		// Emulate a process that died after persisting the claim, before
		// it could observe whether any channel accepted the message.
		if _, ok := personalClaimReminder(a, &a.Tasks[2], now, s.personalZone()); !ok {
			return fmt.Errorf("fixture failed to claim")
		}
		a.Settings.Paused = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.personalTaskTickWithReminder(u, now, func(auth.User, personalReminder) bool {
		t.Fatal("paused account sent a reminder")
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Settings.Paused = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.personal.mu.Lock()
	delete(s.personal.known, personalKey(u))
	s.personal.mu.Unlock()
	var sent []personalReminder
	for i := 0; i < 2; i++ {
		if err := s.personalTaskTickWithReminder(u, now, func(_ auth.User, r personalReminder) bool {
			sent = append(sent, r)
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || sent[0].ID != "recent" || !strings.Contains(sent[0].Text, "verpasst um") {
		t.Fatalf("catch-up submissions: %+v", sent)
	}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		if a.Tasks[1].LastReminder.Status != "missed" || a.Tasks[2].LastReminder.Status != "uncertain" {
			return fmt.Errorf("catch-up receipts: %+v %+v", a.Tasks[1].LastReminder, a.Tasks[2].LastReminder)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalTimedReminderSnooze183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	zone := s.personalZone()
	due := time.Date(2027, 1, 21, 20, 25, 0, 0, zone)
	next := personalTaskWall(due.AddDate(0, 0, 1), "20:25", zone)
	repeat := pa.Repeat{Kind: "days", Every: 1, Start: due.Format(time.DateOnly), Times: []string{"20:25"}}
	task := pa.Task{ID: "scheduled", Action: personalRemindAction, Text: "Backups einrichten", Next: due, Repeat: repeat}
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{task}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var calls []personalReminder
	tick := func(at time.Time) {
		t.Helper()
		if err := s.personalTaskTickWithReminder(u, at, func(_ auth.User, item personalReminder) bool {
			calls = append(calls, item)
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	tick(due)
	now := due.Add(time.Second)
	later := now.Add(10 * time.Minute)
	row, err := s.personalDecideReminder(u, task.ID, "10min", due, now)
	if err != nil || !row.SnoozedUntil.Equal(later) || !row.Next.Equal(next) || row.LastReminder.Decision != "10min" {
		t.Fatalf("snooze should retain next normal run: %+v %v", row, err)
	}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		if got := a.nextDue(); !got.Equal(later) {
			return fmt.Errorf("worker would wake at %s, want %s", got, later)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.personalDecideReminder(u, task.ID, "done", due, now); !errors.Is(err, errPersonalConflict) {
		t.Fatalf("duplicate decision succeeded: %v", err)
	}
	tick(later.Add(-time.Nanosecond))
	tick(later)
	tick(later)
	if len(calls) != 2 || !calls[1].Due.Equal(later) || calls[0].Tag == calls[1].Tag {
		t.Fatalf("expected one initial and one snoozed notification, got %+v", calls)
	}
	if got := personalStatus(t, ts, ts.client, "POST", "/tasks/"+task.ID+"/reminder",
		map[string]any{"action": "done", "due": due}); got != http.StatusConflict {
		t.Fatalf("stale receipt: HTTP %d", got)
	}
	guest, err := ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	other := ts.newClient()
	resp, _ := ts.do(other, "POST", "/api/v1/login", credentials{Name: guest.Name, Password: testPassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second account login: HTTP %d", resp.StatusCode)
	}
	data := map[string]any{"action": "done", "due": later}
	if got := personalStatus(t, ts, other, "POST", "/tasks/"+task.ID+"/reminder", data); got != http.StatusNotFound {
		t.Fatalf("another account changed the reminder: HTTP %d", got)
	}
	row = personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks/"+task.ID+"/reminder", data)
	if row.LastReminder.Decision != "done" || !row.Next.Equal(next) || !row.SnoozedUntil.IsZero() || row.Runs != 1 {
		t.Fatalf("wrong acknowledgement or recurrence: %+v", row)
	}
	if len(personalJobsOf(t, ts, ts.client)) != 0 {
		t.Fatal("a snooze generated a model job")
	}
}

func TestPersonalTimedReminderCoincidentSnooze183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	zone := s.personalZone()
	initial := time.Date(2027, 1, 21, 20, 25, 0, 0, zone)
	next := personalTaskWall(initial.AddDate(0, 0, 1), "20:25", zone)
	task := pa.Task{ID: "recurring", Action: personalRemindAction, Text: "Backups einrichten",
		Next: next, Runs: 1, LastReminder: &pa.ReminderRun{Due: initial, Status: "submitted"},
		Repeat: pa.Repeat{Kind: "days", Every: 1, Start: initial.Format(time.DateOnly), Times: []string{"20:25"}}}
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{task}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	row, err := s.personalDecideReminder(u, task.ID, "tomorrow", initial, initial.Add(time.Minute))
	if err != nil || !row.SnoozedUntil.Equal(next) {
		t.Fatalf("tomorrow should keep the civil time: %+v %v", row, err)
	}
	count := 0
	for i := 0; i < 2; i++ {
		if err := s.personalTaskTickWithReminder(u, next, func(_ auth.User, item personalReminder) bool {
			count++
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	if count != 1 || len(rows) != 1 || rows[0].Runs != 2 || !rows[0].SnoozedUntil.IsZero() || !rows[0].Next.After(next) {
		t.Fatalf("coincident deadlines were not coalesced: %d %+v", count, rows)
	}
}

func TestPersonalTimedReminderPushApp183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, err := ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 1, 21, 19, 25, 0, 0, time.UTC)
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{{ID: "scheduled", Action: personalRemindAction, Text: "Backups einrichten",
			Next: due, Repeat: pa.Repeat{Kind: "once", Start: "2027-01-21", Times: []string{"20:25"}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Capture the real scheduler-to-WebPush call before routing. This
	// account has no real subscriptions; the transport test covers them.
	manager := webpush.New(s.opts.Store)
	s.opts.WebPush = manager
	count := 0
	manager.SetMirror(func(user, kind string, msg webpush.Message) {
		count++
		if user != u.Name || kind != webpush.KindAgent || webpush.AppOf(msg) != webpush.AppAgent {
			t.Fatalf("wrong user, kind or app: %s %s %s (%s)", user, kind, webpush.AppOf(msg), msg.Tag)
		}
		if msg.Body != "Backups einrichten" || msg.URL != "/agent?task=scheduled" ||
			msg.Tag != fmt.Sprintf("personal-agent-remind-scheduled-%d", due.Unix()) {
			t.Fatalf("wrong occurrence payload: %+v", msg)
		}
	})
	s.personalLook(personalKey(u), "test-window", true, time.Now())
	for i := 0; i < 2; i++ {
		if err := s.personalTaskTick(u, due); err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("send count %d", count)
	}
}
