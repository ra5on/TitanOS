package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

func TestPersonalTaskRun183Workflow(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	model.add(personalCallReply("calendar_create", `{"title":"Test","start":"2026-12-10T10:00","duration":45,"calendar":"Privat"}`),
		personalTextReply("Ich habe den Termin vorbereitet."))
	start := time.Now().In(ts.server.personalZone()).Format(time.DateOnly)
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{
		"title": "Testauftrag", "prompt": "Bereite den Testtermin vor.",
		"repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59", "00:00"}, "start": start},
	})
	u, _ := ts.users.Get("alex")
	if err := ts.server.personalTaskTick(u, task.Next); err != nil {
		t.Fatal(err)
	}
	url := "/tasks/" + task.ID + "/runs"
	get := func() []pa.RunRecord { return personalHTTP[[]pa.RunRecord](t, ts, ts.client, "GET", url, nil) }
	first := get()
	if len(first) != 1 || first[0].Trigger != "time" || first[0].Attempt != 1 || first[0].JobID == "" || !first[0].Ended.IsZero() {
		t.Fatalf("initial history: %+v", first)
	}
	workOne(t, ts.server)
	child := personalChild(t, ts, first[0].JobID)
	workOne(t, ts.server) // enters the actual explicit approval flow
	wait := get()
	// 1.83 (AP E.3): the open approvals of a run are approval ids; the
	// approval is the view on the child job.
	if len(wait) != 1 || wait[0].Status != "waiting_approval" || wait[0].Started.IsZero() || len(wait[0].PendingApprovals) != 1 ||
		len(wait[0].Approvals) != 1 || wait[0].PendingApprovals[0] != wait[0].Approvals[0] {
		t.Fatalf("approval history: %+v", wait)
	}
	if aps := personalHTTP[[]personalApprovalView](t, ts, ts.client, "GET", "/approvals?run="+wait[0].ID, nil); len(aps) != 1 || aps[0].JobID != child.ID {
		t.Fatalf("approval of the child job: %+v", aps)
	}
	// 1.83 (AP E.12): a waiting run blocks the next one only with
	// "wait for approvals" (otherwise a new run starts).
	personalHTTP[pa.Task](t, ts, ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"waitForApprovals": true})
	tasks := personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil)
	if err := ts.server.personalTaskTick(u, tasks[0].Next); err != nil {
		t.Fatal(err)
	}
	if skipped := get(); len(skipped) != 2 || skipped[0].Status != "skipped" || skipped[0].JobID != "" || skipped[1].ID != first[0].ID {
		t.Fatalf("looked like a duplicate worker job: %+v", skipped)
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
	for _, path := range []string{url, url + "/" + first[0].ID} {
		if got := personalStatus(t, ts, other, "GET", path, nil); got != http.StatusNotFound {
			t.Fatalf("another account saw the worker journal: HTTP %d", got)
		}
	}
	// The journal follows the authorized job and does not expose its approve token.
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Token == "" {
		t.Fatal("expected actual approval token")
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]any{"token": child.Token})
	workOne(t, ts.server)
	final := personalHTTP[pa.RunRecord](t, ts, ts.client, "GET", url+"/"+first[0].ID, nil)
	if final.Status != "done" || final.Ended.IsZero() || final.Ended.Before(final.Started) || len(final.PendingApprovals) != 0 {
		t.Fatalf("finished run: %+v", final)
	}
}

func TestPersonalTaskRun183Retention(t *testing.T) {
	a := newPersonalAccount()
	now := time.Now()
	a.recordTaskRun(pa.RunRecord{TaskID: "one", ID: "in-flight", Status: "running"})
	for i := range 40 {
		a.recordTaskRun(pa.RunRecord{TaskID: "one", ID: fmt.Sprint(i), Ended: now, Status: "skipped"})
	}
	if n := len(a.RunRecords); n != personalRunsPerTask || a.RunRecords[0].ID != "in-flight" {
		t.Fatalf("task retention: %d / %s", n, a.RunRecords[0].ID)
	}
	for i := range 320 {
		a.recordTaskRun(pa.RunRecord{TaskID: fmt.Sprint(i), ID: fmt.Sprint(i), Ended: now, Status: "done"})
	}
	if n := len(a.RunRecords); n != personalRunsPerAccount || a.RunRecords[0].ID != "in-flight" {
		t.Fatalf("account retention: %d / %s", n, a.RunRecords[0].ID)
	}
}

func TestPersonalTaskRun183LocalOnly(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	var localChats, cloudChats atomic.Int32
	var toolsEnabled atomic.Bool
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			caps := `["completion"]`
			if toolsEnabled.Load() {
				caps = `["completion","tools"]`
			}
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"llama"}}`, caps)
		case "/api/chat":
			localChats.Add(1)
			io.WriteString(w, personalTextReply("Nur lokal."))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(local.Close)
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cloudChats.Add(1)
		http.Error(w, "Unexpected test cloud request", http.StatusBadRequest)
	}))
	t.Cleanup(cloud.Close)
	old := personalOpenAIBase
	personalOpenAIBase = cloud.URL + "/v1"
	t.Cleanup(func() { personalOpenAIBase = old })
	client, err := agent.NewOllama(local.URL)
	if err != nil {
		t.Fatal(err)
	}
	ts.server.personal.localModel = client
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/limits/alex", map[string]any{"cloud": true})
	res, body := ts.request("PUT", "/api/v1/personal-agent/cloud-tools", map[string]any{"accounts": []string{"alex"}})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("allow cloud tools: %d %s", res.StatusCode, body)
	}
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/model", map[string]any{
		"local": "fixture:latest", "cloud": "gpt-test", "tools": true, "key": "sk-test",
	})
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{
		"title": "Hintergrundauftrag", "prompt": "Lokaler Test.", "repeat": map[string]any{"kind": "event"}, "on": []string{"backup"},
	})
	run := func() pa.RunRecord {
		personalHTTP[pa.Job](t, ts, ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, ts.server)
		return personalHTTP[[]pa.RunRecord](t, ts, ts.client, "GET", "/tasks/"+task.ID+"/runs", nil)[0]
	}
	if got := run(); got.Status != "failed" || got.Error != string(errModelTools) || localChats.Load() != 0 || cloudChats.Load() != 0 {
		t.Fatalf("no-tool model received scheduled data or reported success: %+v; local=%d cloud=%d", got, localChats.Load(), cloudChats.Load())
	}
	toolsEnabled.Store(true)
	ts.server.personal.modelHealthMu.Lock()
	clear(ts.server.personal.modelHealth)
	ts.server.personal.modelHealthMu.Unlock()
	if got := run(); got.Status != "done" || localChats.Load() != 1 || cloudChats.Load() != 0 {
		t.Fatalf("scheduled job used the wrong provider: %+v; local=%d cloud=%d", got, localChats.Load(), cloudChats.Load())
	}
}
