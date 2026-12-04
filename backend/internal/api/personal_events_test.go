package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/notify"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.76: a task on messages of the NAS runs once a message of its group
// comes, with the message as its reason, at most every 15 minutes.
func TestPersonalTaskOnEvent(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	if code := personalStatus(t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "x", "prompt": "y", "repeat": map[string]any{"kind": "event"}, "on": []string{"wetter"}}); code != http.StatusBadRequest {
		t.Fatalf("unknown group: %d", code)
	}
	if code := personalStatus(t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "x", "prompt": "y", "repeat": map[string]any{"kind": "event"}}); code != http.StatusBadRequest {
		t.Fatalf("no group: %d", code)
	}
	created := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Sicherung prüfen",
		"prompt": "Finde heraus, warum die Sicherung fehlschlug, und sag mir, was zu tun ist.", "repeat": map[string]any{"kind": "event"}, "on": []string{"backup", "backup"}})
	if created.Repeat.Kind != "event" || !created.Next.IsZero() || len(created.On) != 1 || created.On[0] != "backup" {
		t.Fatalf("created: %+v", created)
	}
	jobsOf := func() []pa.Job {
		var out []pa.Job
		for _, j := range personalHTTP[pa.State](t, ts, ts.client, "GET", "/state", nil).Jobs {
			if strings.HasPrefix(j.Request.RequestID, "task:"+created.ID+":event:") {
				out = append(out, j)
			}
		}
		return out
	}
	msg := notify.Message{Time: time.Now(), Kind: "backup_failed", Title: "Sicherung fehlgeschlagen", Text: "Auftrag Fotos: Ziel nicht erreichbar"}
	ts.server.personalOnEvent(notify.Message{Kind: "update_available", Title: "Update"})
	if n := len(jobsOf()); n != 0 {
		t.Fatalf("another group started it: %d", n)
	}
	ts.server.personalOnEvent(msg)
	jobs := jobsOf()
	if len(jobs) != 1 || jobs[0].Request.Tool != "chat.ask" || !strings.Contains(jobs[0].Request.Prompt, "Ziel nicht erreichbar") ||
		!strings.HasPrefix(jobs[0].Request.Prompt, "Finde heraus") {
		t.Fatalf("run: %+v", jobs)
	}
	ts.server.personalOnEvent(msg)
	if n := len(jobsOf()); n != 1 {
		t.Fatalf("again within 15 minutes: %d", n)
	}
	// Through the bell as titand raises it.
	u, _ := ts.users.Get("alex")
	ts.server.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].LastEvent = time.Now().Add(-time.Hour)
		return nil
	})
	ts.server.personalOnEvent(msg)
	history := personalHTTP[[]pa.RunRecord](t, ts, ts.client, "GET", "/tasks/"+created.ID+"/runs", nil)
	if len(history) != 2 || history[0].Trigger != "event" || history[0].Status != "skipped" || len(jobsOf()) != 1 {
		t.Fatalf("concurrent event was not skipped: %+v", history)
	}
	// 1.83 (Fehler 2): the skipped event is no run.
	if err := ts.server.personalTxn(u, false, func(a *personalAccount) error {
		if a.Tasks[0].Runs != 1 {
			t.Fatalf("skipped event counted: runs=%d", a.Tasks[0].Runs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+jobs[0].ID+"/cancel", nil)
	if err := ts.server.personalTxn(u, true, func(a *personalAccount) error {
		a.Tasks[0].LastEvent = time.Now().Add(-time.Hour)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ts.server.opts.Notify.Notify(notify.Warning, "backup_failed", "Fotos")
	deadline := time.Now().Add(5 * time.Second)
	for len(jobsOf()) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(jobsOf()); n != 2 {
		t.Fatalf("by the notifier: %d", n)
	}
	// An event task is never due by the clock.
	if err := ts.server.personalTaskTick(u, time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := len(jobsOf()); n != 2 {
		t.Fatalf("the clock ran it: %d", n)
	}
}
