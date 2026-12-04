package api

import (
	"net/http"
	"testing"
	"time"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

func TestPersonalTaskCivilClock183(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	stamp := func(s string) time.Time {
		t.Helper()
		value, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, tc := range []struct {
		name, kind, day, after, want string
		clocks                       []string
	}{
		{"before today's alarm", "once", "2026-12-03", "2026-12-03T19:24:59Z", "2026-12-03T19:25:00Z", []string{"20:25"}},
		{"at deadline", "once", "2026-12-03", "2026-12-03T19:25:00Z", "", []string{"20:25"}},
		{"no rollover", "once", "2026-12-03", "2026-12-03T19:26:00Z", "", []string{"20:25"}},
		{"midnight is next civil day", "once", "2026-12-04", "2026-12-03T22:59:59Z", "2026-12-03T23:00:00Z", []string{"00:00"}},
		{"spring gap preserves minutes", "once", "2027-03-28", "2027-03-28T00:00:00Z", "2027-03-28T01:30:00Z", []string{"02:30"}},
		{"shifted time does not overtake another alarm", "days", "2027-03-28", "2027-03-28T00:00:00Z", "2027-03-28T01:00:00Z", []string{"02:30", "03:00"}},
		{"fall overlap chooses first instant", "once", "2027-10-31", "2027-10-31T00:00:00Z", "2027-10-31T00:30:00Z", []string{"02:30"}},
		{"fall overlap cannot recur an hour later", "days", "2027-10-31", "2027-10-31T00:31:00Z", "2027-11-01T01:30:00Z", []string{"02:30"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repeat := pa.Repeat{Kind: tc.kind, Start: tc.day, Times: tc.clocks, Every: 1}
			if err := personalTaskCheck(&repeat); err != nil {
				t.Fatal(err)
			}
			got := personalTaskNext(pa.Task{Repeat: repeat}, stamp(tc.after), berlin)
			var want time.Time
			if tc.want != "" {
				want = stamp(tc.want)
			}
			if !got.Equal(want) {
				t.Fatalf("next = %s (%s UTC), want %s", got, got.UTC(), want)
			}
		})
	}
}

func TestPersonalTaskRejectPastOnce183(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	yesterday := time.Now().In(ts.server.personalZone()).AddDate(0, 0, -1).Format(time.DateOnly)
	tomorrow := time.Now().In(ts.server.personalZone()).AddDate(0, 0, 1).Format(time.DateOnly)
	in := func(title, date string) map[string]any {
		return map[string]any{"title": title, "prompt": "Synthetic clock fixture",
			"repeat": map[string]any{"kind": "once", "times": []string{"20:25"}, "start": date}}
	}
	if got := personalStatus(t, ts, ts.client, "POST", "/tasks", in("Past", yesterday)); got != http.StatusBadRequest {
		t.Fatalf("past time: HTTP %d", got)
	}
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", in("Future", tomorrow))
	if task.Next.IsZero() {
		t.Fatal("future task has no next time")
	}
	if got := personalStatus(t, ts, ts.client, "PUT", "/tasks/"+task.ID, in("Do not save", yesterday)); got != http.StatusBadRequest {
		t.Fatalf("editing to past time: HTTP %d", got)
	}
	tasks := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	if len(tasks) != 1 || tasks[0].Title != "Future" || !tasks[0].Next.Equal(task.Next) {
		t.Fatalf("invalid change persisted: %+v", tasks)
	}
}
