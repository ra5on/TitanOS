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

func TestPersonalScheduleTime183(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 3, 27, 21, 0, 0, 0, zone)
	u := auth.User{Role: auth.RoleUser}
	for _, tc := range []struct {
		name, input, next string
		wantErr           error
	}{
		{"spring gap", `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"2027-03-28T02:30"}`, "2027-03-28T01:30:00Z", nil},
		{"past today", `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"2027-03-27T20:25"}`, "", errPersonalTaskPast},
		{"time format cannot override NAS zone", `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"2027-03-29T20:25Z"}`, "", errPersonalScheduleShape},
		{"mixed time sources", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","when":"2027-03-28T20:25","repeat":{"every":"day","times":["08:00"]}}`, "", errPersonalScheduleShape},
		{"event needs admin", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","on_event":["backup"]}`, "", errPersonalDenied},
		{"daily", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","repeat":{"every":"day","times":["08:00"]}}`, "2027-03-28T06:00:00Z", nil},
		{"repeat bounds", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","repeat":{"every":"day","times":["08:00","08:14"]}}`, "", errPersonalScheduleGap},
		{"weekly cron", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","cron":"0 8 * * 1,3,5"}`, "2027-03-29T06:00:00Z", nil},
		{"monthly cron", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","cron":"25 8 15 * *"}`, "2027-04-15T06:25:00Z", nil},
		{"unsupported calendar rules", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","cron":"0 8 31 * 1"}`, "", errPersonalScheduleCron},
		{"unsupported hour interval", `{"kind":"agent","title":"Backups","prompt":"Sicherungen ansehen","cron":"0 */5 * * *"}`, "", errPersonalScheduleCron},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in personalScheduleInput
			if err := json.Unmarshal([]byte(tc.input), &in); err != nil {
				t.Fatal(err)
			}
			_, at, err := in.task(u, now, zone)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error %v, want %v", err, tc.wantErr)
				}
			} else if err != nil || at.UTC().Format(time.RFC3339) != tc.next {
				t.Fatalf("next %s error %v, want %s", at.UTC(), err, tc.next)
			}
		})
	}
}

func TestPersonalScheduleCreateModelAndApproval183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	u, _ := ts.users.Get("alex")
	zone := ts.server.personalZone()
	tomorrow := time.Now().In(zone).AddDate(0, 0, 1).Format(time.DateOnly)
	tasks := func() []pa.Task { return personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil) }
	reminder := `{"kind":"remind","title":"Backups","text":"Backups einrichten","when":"` + tomorrow + `T20:25"}`
	model.add(personalCallReply("tasks_create", `{"title":"Backups","due":"`+tomorrow+`T20:25"}`),
		personalCallReply("schedule_create", reminder), personalTextReply("Die Erinnerung ist vorbereitet."))
	first := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{
		RequestID: "scheduled-reminder", Tool: "chat.ask", Prompt: "Erinnere mich morgen um 20:25 an Backups einrichten."})
	workOne(t, ts.server)
	child := personalChild(t, ts, first.ID)
	if child.Request.Tool != personalScheduleRemind || !strings.Contains(model.requests[1].toolResult("tasks_create"), "keinen Alarm") {
		t.Fatalf("old path accepted or wrong child: %s", child.Request.Tool)
	}
	workOne(t, ts.server)
	rows := tasks()
	if len(rows) != 1 || rows[0].CreatedBy != "agent" || rows[0].Action != "remind" || rows[0].Next.In(zone).Format("15:04") != "20:25" {
		t.Fatalf("timed reminder did not persist at auto: %+v", rows)
	}

	// Same definition from a second chat returns the stored task, rather than a second alarm.
	model.add(personalCallReply("schedule_create", reminder), personalTextReply("Gleicher Eintrag."))
	second := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{
		RequestID: "scheduled-reminder-duplicate", Tool: "chat.ask", Prompt: "Erinnere mich morgen um 20:25 an Backups einrichten."})
	workOne(t, ts.server)
	duplicate := personalChild(t, ts, second.ID)
	workOne(t, ts.server)
	dup := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+duplicate.ID, nil)
	if dup.Result == nil || !strings.Contains(dup.Result.Text, "schon angelegt") || len(tasks()) != 1 {
		t.Fatalf("duplicate created or receipt missing: %+v", dup.Result)
	}
	// A recurring Agent job always gets the normal preview/approval card.
	if err := ts.server.personalTxn(u, true, func(a *personalAccount) error {
		a.Settings.Rights[personalScheduleAgent] = pa.Auto
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	model.add(personalCallReply("schedule_create", `{"kind":"agent","title":"Postfach","prompt":"Fasse Absender zusammen","repeat":{"every":"day","times":["08:00"]}}`),
		personalTextReply("Der Auftrag wartet auf Freigabe."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{
		RequestID: "scheduled-recurring", Tool: "chat.ask", Prompt: "Fasse jeden Morgen um acht die Absender zusammen."})
	workOne(t, ts.server)
	agentJob := personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	card := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+agentJob.ID, nil)
	if card.Phase != "approval" || card.Preview == nil || !strings.Contains(card.Preview.Text, "08:00") || len(tasks()) != 1 {
		t.Fatalf("recurring job skipped approval: %+v", card)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, ts.server)
	rows = tasks()
	if len(rows) != 2 || rows[1].Action != "agent" || rows[1].Next.In(zone).Format("15:04") != "08:00" {
		t.Fatalf("recurring job not scheduled after approval: %+v", rows)
	}
}

func TestPersonalScheduleRights183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	s := ts.server
	u, _ := ts.users.Get("alex")
	normal, err := ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []auth.User{u, normal} {
		caps := map[string]pa.Capability{
			personalScheduleRemind: {ID: personalScheduleRemind, Effective: pa.Never},
			personalScheduleAgent:  {ID: personalScheduleAgent, Effective: pa.Ask},
		}
		allowed := s.personalOffered(user, caps)["schedule_create"]
		kinds := allowed.Params["properties"].(map[string]any)["kind"].(map[string]any)["enum"].([]string)
		if len(kinds) != 1 || kinds[0] != "agent" {
			t.Fatalf("disabled reminder kind still offered: %v", kinds)
		}
		_, eventsOffered := allowed.Params["properties"].(map[string]any)["on_event"]
		if eventsOffered != user.Role.CanAdminister() {
			t.Fatal("event shape leaks beyond admin")
		}
	}

	tomorrow := time.Now().In(s.personalZone()).AddDate(0, 0, 1).Format(time.DateOnly)
	args := json.RawMessage(`{"tool":"schedule_create","args":{"kind":"agent","title":"Test","prompt":"Fasse Absender zusammen","when":"` + tomorrow + `T20:25"}}`)
	if _, _, _, err := personalParseScheduleRequest(normal, pa.Request{Tool: personalScheduleRemind, Args: args},
		time.Now(), s.personalZone()); !errors.Is(err, errPersonalDenied) {
		t.Fatalf("cannot smuggle agent kind under auto reminder: %v", err)
	}

	if err := s.personalTxn(normal, true, func(a *personalAccount) error {
		a.ScheduleQuota = personalScheduleQuota{Day: time.Now().In(s.personalZone()).Format(time.DateOnly), Count: personalScheduleDailyMax}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	req := pa.Request{Tool: personalScheduleAgent, Args: args}
	preview, err := s.personalPrepareSchedule(t.Context(), normal, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.personalApplySchedule(t.Context(), normal, req, preview); !errors.Is(err, errPersonalScheduleQuota) {
		t.Fatalf("daily quota: %v", err)
	}
	if err := s.personalTxn(normal, false, func(a *personalAccount) error {
		if len(a.Tasks) != 0 {
			t.Fatal("quota violation wrote a task")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
