package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.55 (PLAN §139): scheduled tasks made by hand, repeated as in the
// calendar; each run is an ordinary answer of the Agent.

func TestPersonalTaskNext155(t *testing.T) {
	zone, _ := time.LoadLocation("Europe/Berlin")
	at := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	cases := []struct {
		name  string
		r     pa.Repeat
		runs  int
		after string
		want  string // "" none
	}{
		{"once ahead", pa.Repeat{Kind: "once", Times: []string{"09:00"}, Start: "2026-12-01"}, 0, "2026-11-30 12:00", "2026-12-01 09:00"},
		{"once done", pa.Repeat{Kind: "once", Times: []string{"09:00"}, Start: "2026-12-01"}, 1, "2026-11-30 12:00", ""},
		{"daily later today", pa.Repeat{Kind: "days", Every: 1, Times: []string{"07:00", "18:30"}, Start: "2026-11-01"}, 3, "2026-11-30 12:00", "2026-11-30 18:30"},
		{"every 3 days", pa.Repeat{Kind: "days", Every: 3, Times: []string{"08:00"}, Start: "2026-11-28"}, 0, "2026-11-28 09:00", "2026-12-01 08:00"},
		{"weekdays", pa.Repeat{Kind: "weekdays", Days: []int{1, 3}, Times: []string{"06:45"}, Start: "2026-11-01"}, 0, "2026-11-30 07:00", "2026-12-02 06:45"},
		{"monthly 31st", pa.Repeat{Kind: "monthly", Every: 1, Times: []string{"10:00"}, Start: "2026-10-31"}, 1, "2026-11-01 00:00", "2026-11-30 10:00"},
		{"yearly", pa.Repeat{Kind: "yearly", Times: []string{"08:00"}, Start: "2026-03-15"}, 1, "2026-11-30 00:00", "2027-03-15 08:00"},
		{"every 6 hours", pa.Repeat{Kind: "hours", Every: 6, Times: []string{"00:00"}, Start: "2026-11-30"}, 2, "2026-11-30 13:10", "2026-11-30 18:00"},
		{"end date", pa.Repeat{Kind: "days", Every: 1, Times: []string{"08:00"}, Start: "2026-11-01", End: "date", EndDate: "2026-11-30"}, 0, "2026-11-30 09:00", ""},
		{"end count", pa.Repeat{Kind: "days", Every: 1, Times: []string{"08:00"}, Start: "2026-11-01", End: "count", EndCount: 3}, 3, "2026-11-04 00:00", ""},
		// Over the change to summer time the clock stays the clock.
		{"summer time", pa.Repeat{Kind: "days", Every: 1, Times: []string{"07:00"}, Start: "2027-03-27"}, 1, "2027-03-27 08:00", "2027-03-28 07:00"},
	}
	for _, c := range cases {
		got := personalTaskNext(pa.Task{Repeat: c.r, Runs: c.runs}, at(c.after), zone)
		want := time.Time{}
		if c.want != "" {
			want = at(c.want)
		}
		if !got.Equal(want) {
			t.Errorf("%s: got %v, want %v", c.name, got.In(zone), want)
		}
	}
	bad := []pa.Repeat{
		{Kind: "days", Every: 0, Times: []string{"08:00"}, Start: "2026-11-01"},
		{Kind: "weekdays", Times: []string{"08:00"}, Start: "2026-11-01"},
		{Kind: "days", Every: 1, Times: []string{"25:00"}, Start: "2026-11-01"},
		{Kind: "days", Every: 1, Times: []string{"08:00"}, Start: "gestern"},
		{Kind: "minutes", Every: 1, Times: []string{"08:00"}, Start: "2026-11-01"},
		{Kind: "days", Every: 1, Times: []string{"08:00"}, Start: "2026-11-01", End: "date", EndDate: "2026-10-01"},
	}
	for i, r := range bad {
		if personalTaskCheck(&r) == nil {
			t.Errorf("bad %d accepted: %+v", i, r)
		}
	}
}

func TestPersonalTasksRun155(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	start := time.Now().In(ts.server.personalZone()).Format(time.DateOnly)
	created := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Wetter am Morgen", "prompt": "Wie wird das Wetter heute in 56170?",
		"repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59", "00:00"}, "start": start}})
	if created.ID == "" || created.Next.IsZero() || created.Repeat.Times[0] != "00:00" {
		t.Fatalf("created %+v", created)
	}
	if code := personalStatus(t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "", "prompt": "x", "repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"08:00"}, "start": start}}); code != http.StatusBadRequest {
		t.Fatalf("no title: %d", code)
	}
	// Due now: the tick puts one chat.ask job into the chat of the task.
	u, _ := ts.users.Get("alex")
	if err := ts.server.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].Next = time.Now().Add(-time.Minute)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := ts.server.personalTaskTick(u, time.Now()); err != nil {
		t.Fatal(err)
	}
	state := personalHTTP[pa.State](t, ts, ts.client, "GET", "/state", nil)
	var run *pa.Job
	for i := range state.Jobs {
		if strings.HasPrefix(state.Jobs[i].Request.RequestID, "task:"+created.ID+":") {
			run = &state.Jobs[i]
		}
	}
	if run == nil || run.Request.Tool != "chat.ask" || run.Request.Prompt != "Wie wird das Wetter heute in 56170?" {
		t.Fatalf("no run: %+v", state.Jobs)
	}
	tasks := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	if tasks[0].Runs != 1 || !tasks[0].Next.After(time.Now()) || tasks[0].ChatID != run.Request.ChatID || tasks[0].LastJob != run.ID {
		t.Fatalf("task after run: %+v", tasks[0])
	}
	found := false
	for _, c := range state.Chats {
		found = found || c.ID == run.Request.ChatID && c.Title == "Wetter am Morgen"
	}
	if !found {
		t.Fatal("the run has no chat of the task")
	}
	// A second tick at the same moment adds nothing.
	_ = ts.server.personalTaskTick(u, time.Now())
	if n := len(personalHTTP[pa.State](t, ts, ts.client, "GET", "/state", nil).Jobs); n != len(state.Jobs) {
		t.Fatalf("ran twice: %d jobs", n)
	}
	// Pause, run now, delete.
	paused := personalHTTP[pa.Task](t, ts, ts.client, "PUT", "/tasks/"+created.ID, map[string]any{"paused": true})
	if !paused.Paused || paused.Title != "Wetter am Morgen" {
		t.Fatalf("pause: %+v", paused)
	}
	if got := personalStatus(t, ts, ts.client, "POST", "/tasks/"+created.ID+"/run", nil); got != http.StatusConflict {
		t.Fatalf("manual run overlapped pending run: %d", got)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+run.ID+"/cancel", nil)
	now := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/tasks/"+created.ID+"/run", nil)
	if now.Request.ChatID != run.Request.ChatID || now.ID == run.ID {
		t.Fatalf("run now: %+v", now)
	}
	personalHTTP[map[string]bool](t, ts, ts.client, "DELETE", "/tasks/"+created.ID, nil)
	if got := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil); len(got) != 0 {
		t.Fatalf("not deleted: %+v", got)
	}
}
