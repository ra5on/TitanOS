package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

func TestPersonalScheduleManage183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	model := personalModelServer(t, ts)
	u, _ := ts.users.Get("alex")
	zone := s.personalZone()
	next := time.Now().AddDate(0, 0, 1)
	id := "local-reminder"
	other, err := ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		account auth.User
		title   string
	}{{u, "Backups"}, {other, "Do not disclose this schedule"}} {
		account, title := row.account, row.title
		if err := s.personalTxn(account, true, func(a *personalAccount) error {
			a.Tasks = []pa.Task{{ID: id, Action: personalRemindAction, Title: title,
				Text: title + " prüfen", Prompt: personalReminderFallback, Next: next,
				Repeat: pa.Repeat{Kind: "once", Start: next.In(zone).Format(time.DateOnly), Times: []string{next.In(zone).Format("15:04")}}}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	toolRun := func(requestID, name, args string) pa.Job {
		t.Helper()
		model.add(personalCallReply(name, args), personalTextReply("Die Änderung ist vorbereitet."))
		parent := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{
			RequestID: requestID, Tool: "chat.ask", Prompt: "Ändere diesen Zeitplan."})
		workOne(t, s)
		child := personalChild(t, ts, parent.ID)
		if child.Request.Tool != personalScheduleManageNames[name] {
			t.Fatalf("wrong child: %+v", child)
		}
		workOne(t, s)
		return personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	}
	tasks := func() []pa.Task { return personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil) }
	r := pa.Request{Tool: personalScheduleList, Args: json.RawMessage(`{"tool":"schedule_list","args":{}}`)}
	list, err := s.personalPrepareScheduleList(t.Context(), u, r)
	if err != nil || !strings.Contains(list.Text, "Backups") || strings.Contains(list.Text, "Do not disclose") {
		t.Fatalf("list scope: %s %v", list.Text, err)
	}

	status := toolRun("update-schedule", "schedule_update", `{"id":"local-reminder","text":"Backups testen"}`)
	rows := tasks()
	if status.Status != "done" || len(rows) != 1 || rows[0].Text != "Backups testen" || !rows[0].Next.Equal(next) {
		t.Fatalf("update did not preserve schedule: %+v %+v", status, rows)
	}
	card := toolRun("run-schedule", "schedule_run", `{"id":"local-reminder"}`)
	rows = tasks()
	if card.Phase != "approval" || !rows[0].ImmediateAt.IsZero() {
		t.Fatalf("manual run skipped approval: %+v %+v", card, rows)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, s)
	rows = tasks()
	if rows[0].ImmediateAt.IsZero() || !rows[0].Next.Equal(next) {
		t.Fatalf("manual reminder moved the schedule: %+v", rows)
	}
	at := rows[0].ImmediateAt
	notify := 0
	for i := 0; i < 2; i++ {
		if err := s.personalTaskTickWithReminder(u, at, func(_ auth.User, item personalReminder) bool {
			notify++
			if item.Text != "Backups testen" || !strings.Contains(item.Tag, "-manual-") {
				t.Fatalf("wrong notification %+v", item)
			}
			return true
		}); err != nil {
			t.Fatal(err)
		}
	}
	if notify != 1 || !tasks()[0].Next.Equal(next) || tasks()[0].Runs != 0 {
		t.Fatalf("manual reminder did not dispatch once without changing recurrence: %d %+v", notify, tasks())
	}

	card = toolRun("delete-schedule", "schedule_delete", `{"id":"local-reminder"}`)
	if card.Phase != "approval" || len(tasks()) != 1 {
		t.Fatalf("delete skipped approval: %+v", card)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, s)
	if len(tasks()) != 0 {
		t.Fatalf("delete did not execute: %+v", tasks())
	}
	if err := s.personalTxn(other, false, func(a *personalAccount) error {
		if len(a.Tasks) != 1 || a.Tasks[0].Title != "Do not disclose this schedule" || !a.Tasks[0].ImmediateAt.IsZero() {
			t.Fatal("actions affected the other account")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalScheduleChangeStale183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{{ID: "scheduled", Title: "Same ID", Prompt: "Old instruction",
			Repeat: pa.Repeat{Kind: "once", Start: "2030-01-21", Times: []string{"12:00"}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	req := pa.Request{Tool: personalScheduleDelete,
		Args: json.RawMessage(`{"tool":"schedule_delete","args":{"id":"scheduled"}}`)}
	preview, err := s.personalPrepareScheduleMutation(t.Context(), u, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].Prompt = "New instruction"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.personalApplyScheduleMutation(t.Context(), u, req, preview); !errors.Is(err, errPersonalConflict) {
		t.Fatalf("stale confirmation applied to changed plan: %v", err)
	}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		if len(a.Tasks) != 1 || a.Tasks[0].Prompt != "New instruction" {
			t.Fatal("stale deletion changed the account")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
