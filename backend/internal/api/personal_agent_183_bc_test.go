package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 AP B (rest), AP C (rest) and the errors of the earlier work.

// personalClockAt moves the clock of the schedules to a wall time.
func personalClockAt(ts *testServer, at time.Time) {
	ts.server.personal.clock = func() time.Time { return at }
}

// Fehler 1: an approval past midnight – or days later – finds the same
// schedule; a one-time moment that went by is a clear failure.
func TestPersonal183ApprovalAfterMidnight(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	zone := ts.server.personalZone()
	base := time.Now().In(zone).AddDate(0, 0, 3)
	evening := time.Date(base.Year(), base.Month(), base.Day(), 23, 50, 0, 0, zone)
	personalClockAt(ts, evening)
	model.add(personalCallReply("schedule_create", `{"kind":"agent","title":"Postfach","prompt":"Fasse Absender zusammen","repeat":{"every":"day","times":["08:00"]}}`),
		personalTextReply("Der Auftrag wartet auf Freigabe."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "midnight", Tool: "chat.ask", Prompt: "Fasse jeden Morgen um acht die Absender zusammen."})
	workOne(t, ts.server)
	child := personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	card := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if card.Phase != "approval" || !strings.Contains(card.Preview.Text, "nächster Lauf: ") {
		t.Fatalf("no card: %+v", card)
	}
	// Two days and a bit later the person approves.
	later := evening.Add(2*24*time.Hour + 20*time.Minute)
	personalClockAt(ts, later)
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, ts.server)
	done := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+card.ID, nil)
	if done.Status != "done" {
		t.Fatalf("late approval: %s %s phase %s", done.Status, done.Error, done.Phase)
	}
	rows := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	want := time.Date(later.Year(), later.Month(), later.Day(), 8, 0, 0, 0, zone)
	if len(rows) != 1 || rows[0].Repeat.Start != evening.Format(time.DateOnly) || !rows[0].Next.Equal(want) {
		t.Fatalf("task: %+v, want start %s next %s", rows, evening.Format(time.DateOnly), want)
	}

	// A one-time reminder at 23:55 approved at 00:10 the next day.
	model.add(personalCallReply("schedule_create", `{"kind":"agent","title":"Kurz","prompt":"Sag hallo","when":"`+evening.Format(time.DateOnly)+`T23:55"}`),
		personalTextReply("Wartet."))
	personalClockAt(ts, evening)
	j = personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "midnight-once", Tool: "chat.ask", Prompt: "Sag heute um 23:55 hallo."})
	workOne(t, ts.server)
	child = personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	card = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	personalClockAt(ts, evening.Add(20*time.Minute))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, ts.server)
	if failed := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+card.ID, nil); failed.Status != "failed" || failed.Error != string(errPersonalTimePassed) {
		t.Fatalf("past one-time schedule: %s %s", failed.Status, failed.Error)
	}
	if n := len(personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)); n != 1 {
		t.Fatalf("past schedule was created: %d", n)
	}
}

// Fehler 1 for schedule_update: a run of the schedule while the approval
// waits is no conflict, a change of its content is.
func TestPersonal183UpdateAfterRun(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	zone := s.personalZone()
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{{ID: "daily", Title: "Postfach", Prompt: "Fasse zusammen", Action: "agent",
			Repeat: pa.Repeat{Kind: "days", Every: 1, Start: "2026-01-01", Times: []string{"08:00"}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	proposed := time.Now().In(zone).Add(-26 * time.Hour).UTC().Truncate(time.Second)
	req := pa.Request{Tool: personalScheduleUpdate,
		Args: json.RawMessage(`{"tool":"schedule_update","args":{"id":"daily","repeat":{"every":"day","times":["09:00"]}},"ref":"` + proposed.Format(time.RFC3339) + `"}`)}
	preview, err := s.personalPrepareScheduleMutation(t.Context(), u, req)
	if err != nil {
		t.Fatal(err)
	}
	// The schedule ran meanwhile.
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].Runs, a.Tasks[0].Last, a.Tasks[0].LastJob = 3, time.Now().UTC(), "job"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	again, err := s.personalPrepareScheduleMutation(t.Context(), u, req)
	if err != nil || personalDigest(&again) != personalDigest(&preview) {
		t.Fatalf("preview changed by a run: %v", err)
	}
	if _, err := s.personalApplyScheduleMutation(t.Context(), u, req, preview); err != nil {
		t.Fatalf("run counted as conflict: %v", err)
	}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		got := a.Tasks[0]
		if got.Repeat.Times[0] != "09:00" || got.Repeat.Start != proposed.In(zone).Format(time.DateOnly) || !got.Next.After(time.Now()) || got.Next.In(zone).Format("15:04") != "09:00" {
			t.Fatalf("updated task: %+v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Fehler 2 and 3: a skipped occurrence (busy, storage limit) is logged as
// skipped and does not count as a run; the task does not pause silently.
func TestPersonal183SkippedOccurrences(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	personalModelServer(t, ts)
	s := ts.server
	u, _ := ts.users.Get("alex")
	zone := s.personalZone()
	start := time.Now().In(zone).AddDate(0, 0, -2).Format(time.DateOnly)
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks = []pa.Task{{ID: "hourly", Title: "Stündlich", Prompt: "Prüfe etwas", Action: "agent",
			Repeat: pa.Repeat{Kind: "hours", Every: 1, Start: start, Times: []string{"00:00"}, End: "count", EndCount: 2}}}
		a.Tasks[0].Next = time.Now().Add(-time.Minute)
		// A run of it is still active: the next occurrence is skipped.
		a.Jobs = append(a.Jobs, pa.Job{ID: "busy", Status: "running", Updated: time.Now().UTC()})
		a.RunRecords = []pa.RunRecord{{ID: "active", TaskID: "hourly", Status: "running", JobID: "busy", Queued: time.Now()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.personalTaskTickWithReminder(u, time.Now(), func(auth.User, personalReminder) bool { return true }); err != nil {
		t.Fatal(err)
	}
	var task pa.Task
	var skipped int
	read := func() {
		skipped = 0
		if err := s.personalTxn(u, false, func(a *personalAccount) error {
			task = a.Tasks[0]
			for _, r := range a.RunRecords {
				if r.Status == "skipped" {
					skipped++
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if task.Runs != 0 || !task.Last.IsZero() || task.Next.IsZero() || task.Paused || skipped != 1 {
		t.Fatalf("busy occurrence counted: runs=%d last=%v next=%v paused=%v skipped=%d", task.Runs, task.Last, task.Next, task.Paused, skipped)
	}
	// Storage limit: every record is a live run, nothing may be evicted.
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.RunRecords = nil
		for i := 0; i < personalRunsPerAccount; i++ {
			id := fmt.Sprintf("live%d", i)
			a.Jobs = append(a.Jobs, pa.Job{ID: id, Status: "running", Updated: time.Now().UTC()})
			a.RunRecords = append(a.RunRecords, pa.RunRecord{ID: id, TaskID: "other", JobID: id, Status: "running", Queued: time.Now().UTC()})
		}
		a.Tasks[0].Next = time.Now().Add(-time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.personalTaskTickWithReminder(u, time.Now(), func(auth.User, personalReminder) bool { return true }); err != nil {
		t.Fatal(err)
	}
	read()
	if task.Runs != 0 || task.Paused || task.Next.IsZero() || skipped != 1 {
		t.Fatalf("full storage paused or counted: runs=%d paused=%v next=%v skipped=%d", task.Runs, task.Paused, task.Next, skipped)
	}
}

// Fehler 5: decided by the call. The mixed request can do both.
func TestPersonal183MixedReminderAndTask(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	tomorrow := time.Now().In(ts.server.personalZone()).AddDate(0, 0, 1).Format(time.DateOnly)
	model.add(personalCallReply("schedule_create", `{"kind":"remind","title":"Müll","text":"Müll rausbringen","when":"`+tomorrow+`T08:00"}`),
		personalCallReply("tasks_create", `{"title":"Steuer machen"}`),
		personalCallReply("tasks_create", `{"title":"Müll","due":"`+tomorrow+`T08:00"}`),
		personalTextReply("Beides vorbereitet."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "mixed", Tool: "chat.ask", Prompt: "Erinnere mich morgen um 8 an den Müll und lege die Aufgabe Steuer machen an."})
	workOne(t, ts.server)
	tools := map[string]int{}
	for _, job := range personalJobsOf(t, ts, ts.client) {
		if job.Parent == j.ID {
			tools[job.Request.Tool]++
		}
	}
	if tools[personalScheduleRemind] != 1 || tools["reminders.create"] != 1 {
		t.Fatalf("children: %v", tools)
	}
	if res := model.last().toolResult("tasks_create"); !strings.Contains(res, "schedule_create") {
		t.Fatalf("timed task not refused: %s", res)
	}
	for args, want := range map[string]bool{
		`{"title":"X","due":"2026-12-05T08:00"}`:   true,
		`{"title":"X","due":"2026-12-05"}`:         false,
		`{"title":"Um 8 Uhr Müll"}`:                true,
		`{"title":"Steuer","notes":"bis Freitag"}`: false,
	} {
		if got := personalTaskArgsTimed(json.RawMessage(args)); got != want {
			t.Errorf("%s: %v", args, got)
		}
	}
}

// B.2: a reminder leaves a run record, speaks the person's language, and a
// one-time reminder is done and gone 30 days later.
func TestPersonal183ReminderRunRecord(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	now := time.Now()
	add := func(id, text string, due time.Time, kind string) {
		if err := s.personalTxn(u, true, func(a *personalAccount) error {
			a.Tasks = append(a.Tasks, pa.Task{ID: id, Title: text, Action: personalRemindAction, Text: text, Prompt: personalReminderFallback,
				Repeat: pa.Repeat{Kind: kind, Every: 1, Start: due.In(s.personalZone()).Format(time.DateOnly), Times: []string{due.In(s.personalZone()).Format("15:04")}},
				Next:   due})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("de", "Backups einrichten", now.Add(-10*time.Second), "once")
	add("en", "Call the plumber", now.Add(-10*time.Second), "days")
	var sent []personalReminder
	if err := s.personalTaskTickWithReminder(u, now, func(_ auth.User, r personalReminder) bool { sent = append(sent, r); return r.ID == "de" }); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 {
		t.Fatalf("sent: %+v", sent)
	}
	for _, r := range sent {
		if r.English != (r.ID == "en") || personalReminderTitle(r) != map[bool]string{false: "Erinnerung", true: "Reminder"}[r.English] {
			t.Fatalf("language: %+v", r)
		}
	}
	runs := map[string]pa.RunRecord{}
	var done pa.Task
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		for _, r := range a.RunRecords {
			runs[r.TaskID] = r
		}
		done = a.Tasks[0]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if runs["de"].Status != "done" || runs["de"].Trigger != "time" || runs["en"].Status != "failed" || runs["de"].Ended.IsZero() {
		t.Fatalf("runs: %+v", runs)
	}
	if done.Done.IsZero() || !done.Next.IsZero() {
		t.Fatalf("one-time reminder not done: %+v", done)
	}
	// 30 days later: hidden in the list, removed at the next write.
	if err := s.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].Done = now.Add(-31 * 24 * time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		if len(a.Tasks) != 1 || a.Tasks[0].ID != "en" {
			t.Fatalf("done reminder kept: %+v", a.Tasks)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// B: the list shows reminders in the zone of the NAS, made by the person.
func TestPersonal183TaskListZoneAndCreator(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	day := time.Now().In(ts.server.personalZone()).AddDate(0, 0, 2).Format(time.DateOnly)
	personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Backups", "action": "remind", "text": "Backups einrichten",
		"repeat": map[string]any{"kind": "once", "start": day, "times": []string{"20:25"}}})
	var rows []struct {
		pa.Task
		Zone string `json:"zone"`
	}
	rows = personalHTTP[[]struct {
		pa.Task
		Zone string `json:"zone"`
	}](t, ts, ts.client, "GET", "/tasks", nil)
	if len(rows) != 1 || rows[0].CreatedBy != "person" || rows[0].Zone != ts.server.personalZone().String() {
		t.Fatalf("rows: %+v", rows)
	}
}

// personalScheduleNextText names the weekday.
func TestPersonal183NextTextWeekday(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 8, 0, 0, 0, zone)
	if got := personalScheduleNextText(at, zone, false); got != "nächster Lauf: Fr 04.12.2026 08:00 (Europe/Berlin)" {
		t.Fatal(got)
	}
	if got := personalScheduleNextText(at, zone, true); got != "next run: Fri 12/04/2026 08:00 (Europe/Berlin)" {
		t.Fatal(got)
	}
}

// refreshTaskRuns: a run ends in the same write as its job, so a job that
// leaves later (chat deleted) or a long audit never turns it into
// cancelled/job_removed; a reminder's record has no job and stays.
func TestPersonal183RunRecordsSurviveJobChurn(t *testing.T) {
	now := time.Now().UTC()
	a := newPersonalAccount()
	j := pa.Job{ID: "j1", Status: "running", Updated: now, Request: pa.Request{RequestID: "task:t:1"}}
	for i := 0; i < 200; i++ {
		j.Audit = append(j.Audit, pa.Audit{Time: now, State: "running"})
	}
	a.Jobs = []pa.Job{j}
	a.Tasks = []pa.Task{{ID: "rem", Action: personalRemindAction}}
	a.RunRecords = []pa.RunRecord{{ID: "r1", TaskID: "t", JobID: "j1", Status: "running", Queued: now},
		{ID: "r2", TaskID: "rem", Status: "running", Queued: now}}
	a.refreshTaskRuns()
	a.Jobs[0].Status, a.Jobs[0].Updated = "done", now.Add(time.Second)
	a.refreshTaskRuns()
	if r := a.RunRecords[0]; r.Status != "done" || r.Started.IsZero() {
		t.Fatalf("run: %+v", r)
	}
	a.Jobs = nil // the person deleted the chat
	a.refreshTaskRuns()
	if r := a.RunRecords[0]; r.Status != "done" || r.Error != "" {
		t.Fatalf("finished run rewritten: %+v", r)
	}
	if r := a.RunRecords[1]; r.Status != "running" || !r.Ended.IsZero() {
		t.Fatalf("reminder record clobbered: %+v", r)
	}
	a.RunRecords[1].Queued = now.Add(-time.Hour)
	a.refreshTaskRuns()
	if r := a.RunRecords[1]; r.Status != "uncertain" || r.Ended.IsZero() {
		t.Fatalf("interrupted reminder record: %+v", r)
	}
}
