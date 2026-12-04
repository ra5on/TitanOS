package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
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
			item.Tag != fmt.Sprintf("personal-remind-%s-%d", task.ID, task.Next.Unix()) {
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
		if _, ok := personalClaimReminder(&a.Tasks[2], now, s.personalZone()); !ok {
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
