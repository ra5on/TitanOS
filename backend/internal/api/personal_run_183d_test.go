package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP D): runs of tasks in the worker – history, journal, retries,
// escalation, limits, continuation and restart. Fake clock, fake model.

// personalRunModel is a local fake model: each reply may wait (a timeout
// for a short round) and the model may lack tools.
type personalRunModel struct {
	mu       sync.Mutex
	replies  []personalRunReply
	requests []personalModelRequest
	noTools  bool
}

type personalRunReply struct {
	wait time.Duration
	body string
}

func (m *personalRunModel) add(r ...personalRunReply) {
	m.mu.Lock()
	m.replies = append(m.replies, r...)
	m.mu.Unlock()
}

func (m *personalRunModel) last() personalModelRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.requests) == 0 {
		return personalModelRequest{}
	}
	return m.requests[len(m.requests)-1]
}

func personalRunModelServer(t *testing.T, ts *testServer) *personalRunModel {
	t.Helper()
	m := &personalRunModel{}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fixture:latest"}]}`)
		case "/api/show":
			m.mu.Lock()
			caps := `["completion","tools"]`
			if m.noTools {
				caps = `["completion"]`
			}
			m.mu.Unlock()
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"llama"}}`, caps)
		case "/api/chat":
			var req personalModelRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			m.mu.Lock()
			m.requests = append(m.requests, req)
			reply := personalRunReply{body: personalTextReply("Fertig.")}
			if len(m.replies) > 0 {
				reply, m.replies = m.replies[0], m.replies[1:]
			}
			m.mu.Unlock()
			if reply.wait > 0 {
				select {
				case <-time.After(reply.wait):
				case <-r.Context().Done():
					return
				}
			}
			io.WriteString(w, reply.body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	ts.server.personal.localModel, _ = agent.NewOllama(h.URL)
	return m
}

// personalRunClock is a fake clock the test moves.
type personalRunClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *personalRunClock) get() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *personalRunClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type personalRunFixture struct {
	ts     *testServer
	model  *personalRunModel
	clock  *personalRunClock
	user   auth.User
	mu     sync.Mutex
	pushes []personalPush
}

func newPersonalRunFixture(t *testing.T) *personalRunFixture {
	t.Helper()
	ts, _ := personalAgentFixture(t)
	f := &personalRunFixture{ts: ts, model: personalRunModelServer(t, ts), clock: &personalRunClock{now: time.Now()}}
	ts.server.personal.clock = f.clock.get
	ts.server.personal.roundTime = 150 * time.Millisecond
	ts.server.personal.onPush = func(p personalPush) {
		f.mu.Lock()
		f.pushes = append(f.pushes, p)
		f.mu.Unlock()
	}
	f.user, _ = ts.users.Get("alex")
	return f
}

// pushCount counts the messages about failures: escalations and the
// general "needs your attention" notice (not results or approvals).
func (f *personalRunFixture) pushCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.pushes {
		if p.Kind == personalPushFailure { // 1.83 (AP J): was "blocker"/"failed"
			n++
		}
	}
	return n
}

func (f *personalRunFixture) lastPush() personalPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.pushes) - 1; i >= 0; i-- {
		if f.pushes[i].Kind == personalPushFailure {
			return f.pushes[i]
		}
	}
	return personalPush{}
}

func (f *personalRunFixture) task(t *testing.T, extra map[string]any) pa.Task {
	t.Helper()
	start := time.Now().In(f.ts.server.personalZone()).Format(time.DateOnly)
	in := map[string]any{"title": "Postfach prüfen", "prompt": "Prüfe den Server und berichte kurz.",
		"repeat": map[string]any{"kind": "days", "every": 1, "times": []string{"23:59"}, "start": start}}
	for k, v := range extra {
		in[k] = v
	}
	return personalHTTP[pa.Task](t, f.ts, f.ts.client, "POST", "/tasks", in)
}

func (f *personalRunFixture) runs(t *testing.T, id string) []pa.RunRecord {
	t.Helper()
	return personalHTTP[[]pa.RunRecord](t, f.ts, f.ts.client, "GET", "/tasks/"+id+"/runs", nil)
}

func (f *personalRunFixture) taskNow(t *testing.T, id string) pa.Task {
	t.Helper()
	for _, task := range personalHTTP[[]pa.Task](t, f.ts, f.ts.client, "GET", "/tasks", nil) {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("task %s gone", id)
	return pa.Task{}
}

func (f *personalRunFixture) noClaim(t *testing.T) {
	t.Helper()
	if lease, err := f.ts.server.personalClaim(); err != nil || lease != "" {
		t.Fatalf("a job ran before its time: %q %v", lease, err)
	}
}

var personalRunTimeout = personalRunReply{wait: 2 * time.Second, body: personalTextReply("zu spät")}

// Acceptance: two timeouts, then success – one logical run, Attempt 3, no
// pause and no message for the passing failures.
func TestPersonalRun183DRetryAfterTimeouts(t *testing.T) {
	f := newPersonalRunFixture(t)
	f.model.add(personalRunTimeout, personalRunTimeout, personalRunReply{body: personalTextReply("Alles in Ordnung.")})
	task := f.task(t, nil)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "running" || runs[0].Attempt != 2 || len(runs[0].Attempts) != 1 || runs[0].Attempts[0].Error != string(errModelTimeout) {
		t.Fatalf("first retry: %+v", runs)
	}
	if got := runs[0].RetryAt.Sub(f.clock.get()); got < 59*time.Second || got > 61*time.Second {
		t.Fatalf("first backoff %v, want 1 min", got)
	}
	if state := f.taskNow(t, task.ID).State; state != "running" {
		t.Fatalf("state while waiting for the retry: %q", state)
	}
	f.noClaim(t)
	f.clock.add(61 * time.Second)
	workOne(t, f.ts.server)
	runs = f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Attempt != 3 || runs[0].RetryAt.Sub(f.clock.get()) < 299*time.Second {
		t.Fatalf("second retry: %+v", runs)
	}
	f.noClaim(t)
	f.clock.add(5*time.Minute + time.Second)
	workOne(t, f.ts.server)
	runs = f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "done" || runs[0].Attempt != 3 || len(runs[0].Attempts) != 2 || runs[0].Summary != "Alles in Ordnung." {
		t.Fatalf("logical run: %+v", runs)
	}
	now := f.taskNow(t, task.ID)
	if now.Paused || now.Failures != 0 || now.Escalation != nil || now.State != "idle" {
		t.Fatalf("task after success: %+v", now)
	}
	if n := f.pushCount(); n != 0 {
		t.Fatalf("passing failures were reported: %d", n)
	}
	// The jobs of the attempts carry the retry marks of the same occurrence.
	var marks []string
	_ = f.ts.server.personalTxn(f.user, false, func(a *personalAccount) error {
		for _, j := range a.Jobs {
			if strings.HasPrefix(j.Request.RequestID, "task:"+task.ID+":") {
				marks = append(marks, j.Request.RequestID)
			}
		}
		return nil
	})
	if len(marks) != 3 || !strings.HasSuffix(marks[1], ":retry1") || !strings.HasSuffix(marks[2], ":retry2") || !strings.HasPrefix(marks[2], marks[0]) {
		t.Fatalf("request ids: %v", marks)
	}
}

// Acceptance: three lasting failures – no retry, each reported, the task
// pauses with a message, reminds every 6 hours until "Gesehen".
func TestPersonalRun183DPermanentFailuresPause(t *testing.T) {
	f := newPersonalRunFixture(t)
	f.model.noTools = true
	task := f.task(t, nil)
	for i := 1; i <= 3; i++ {
		personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, f.ts.server)
		run := f.runs(t, task.ID)[0]
		if run.Status != "failed" || run.Error != string(errModelTools) || run.Attempt != 1 || len(run.Attempts) != 0 {
			t.Fatalf("run %d: %+v", i, run)
		}
		if n := f.pushCount(); n != i {
			t.Fatalf("after %d lasting failures %d messages", i, n)
		}
	}
	now := f.taskNow(t, task.ID)
	if !now.Paused || now.State != "paused" || now.Escalation == nil || !now.Escalation.Paused || now.Failures != 3 {
		t.Fatalf("task not paused: %+v", now)
	}
	if p := f.lastPush(); !strings.Contains(p.Body, "pausiert") || !strings.Contains(p.Body, "Werkzeuge") || p.Kind != personalPushFailure || p.Link != "/agent?task="+task.ID {
		t.Fatalf("pause message: %+v", p)
	}
	// Reminder after 6 hours (fake clock, the existing tick), then quiet.
	if err := f.ts.server.personalTaskTick(f.user, f.clock.get().Add(5*time.Hour)); err != nil || f.pushCount() != 3 {
		t.Fatalf("reminded too early: %v %d", err, f.pushCount())
	}
	at := f.clock.get().Add(6*time.Hour + time.Minute)
	if err := f.ts.server.personalTaskTick(f.user, at); err != nil || f.pushCount() != 4 || !strings.Contains(f.lastPush().Body, "weiter pausiert") {
		t.Fatalf("no reminder: %v %d %+v", err, f.pushCount(), f.lastPush())
	}
	if next := f.taskNow(t, task.ID).Escalation.Next; next.Sub(at) != 6*time.Hour {
		t.Fatalf("next reminder %v", next.Sub(at))
	}
	acked := personalHTTP[pa.Task](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/ack", nil)
	if acked.Escalation != nil || acked.Failures != 0 || !acked.Paused {
		t.Fatalf("acknowledged: %+v", acked)
	}
	if err := f.ts.server.personalTaskTick(f.user, at.Add(13*time.Hour)); err != nil || f.pushCount() != 4 {
		t.Fatalf("reminded after Gesehen: %v %d", err, f.pushCount())
	}
}

// The right "Nie" for chat.ask no longer pauses a task silently: the
// occurrence is a failed run, reported, and counts towards the pause.
func TestPersonalRun183DNeverIsReported(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	personalHTTP[pa.State](t, f.ts, f.ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"chat.ask": "never"}})
	if err := f.ts.server.personalTaskTick(f.user, task.Next); err != nil {
		t.Fatal(err)
	}
	now := f.taskNow(t, task.ID)
	runs := f.runs(t, task.ID)
	if now.Paused || now.Next.IsZero() || len(runs) != 1 || runs[0].Status != "failed" || runs[0].Error != "permission_never" || f.pushCount() != 1 || now.State != "failed" {
		t.Fatalf("silent pause: %+v %+v pushes=%d", now, runs, f.pushCount())
	}
}

// Acceptance: a restart in the middle of a run (simulated through the
// persisted state) continues it exactly once; a message it sent before is
// not sent again; a second restart ends the run as "interrupted".
func TestPersonalRun183DRestart(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	crash := func() pa.RunRecord {
		t.Helper()
		lease, err := f.ts.server.personalClaim()
		if err != nil || lease == "" {
			t.Fatalf("claim: %q %v", lease, err)
		}
		var run pa.RunRecord
		// What personalStep persists when it begins; then titand stops and
		// the lease (RAM) is gone.
		if err := f.ts.server.personalTxn(f.user, true, func(a *personalAccount) error {
			l := f.ts.server.personal.leases[lease]
			j, err := a.find(l.Job)
			if err != nil {
				return err
			}
			j.Status, j.Phase = "running", "preparing"
			a.Plans[j.ID].Claim = lease
			run = *a.personalRunForJob(j.ID)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f.ts.server.personal.mu.Lock()
		clear(f.ts.server.personal.leases)
		f.ts.server.personal.mu.Unlock()
		return run
	}
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	run := crash()
	// The answer before the stop had sent its message already.
	f.ts.server.personalRunKeyAdd(f.user, &personalRunCtx{RunID: run.ID, Keys: map[string]bool{}}, "notify:"+personalDigest("Server läuft normal.")[:32])
	f.noClaim(t) // the restart is noticed and the job queued again
	f.model.add(personalRunReply{body: personalCallReply("notify_me", `{"text":"Server läuft normal."}`)},
		personalRunReply{body: personalTextReply("Bericht gesendet.")})
	workOne(t, f.ts.server)
	if got := f.model.last().toolResult("notify_me"); !strings.Contains(got, "schon gesendet") {
		t.Fatalf("message sent twice after the restart: %s", got)
	}
	runs := f.runs(t, task.ID)
	if len(runs) != 1 || runs[0].Status != "done" || runs[0].Recovered != 1 || runs[0].Attempt != 1 {
		t.Fatalf("continued run: %+v", runs)
	}
	if n := f.pushCount(); n != 0 {
		t.Fatalf("messages: %d", n)
	}
	// Two restarts in one run: it ends once, reported once.
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	crash()
	f.noClaim(t)
	crash()
	f.noClaim(t)
	runs = f.runs(t, task.ID)
	if runs[0].Status != "failed" || runs[0].Error != "interrupted" || runs[0].Recovered != 1 || f.pushCount() != 1 {
		t.Fatalf("second restart: %+v pushes=%d", runs[0], f.pushCount())
	}
	f.noClaim(t)
	if f.pushCount() != 1 {
		t.Fatal("reported twice")
	}
	// A change of the run that was executing at the stop ends uncertain:
	// the run reports it once (no general notice beside the escalation).
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	if err := f.ts.server.personalTxn(f.user, true, func(a *personalAccount) error {
		run := a.RunRecords[len(a.RunRecords)-1]
		root, err := a.find(run.JobID)
		if err != nil {
			return err
		}
		root.Status, root.Phase = "done", "complete"
		now := time.Now().UTC()
		child := pa.Job{ID: personalID(), Parent: root.ID, Request: pa.Request{Tool: "calendar.create", ChatID: root.Request.ChatID, RequestID: "agent-x"},
			Status: "running", Phase: "executing", Created: now, Updated: now, TotalSteps: 1}
		a.Jobs = append(a.Jobs, child)
		a.Plans[child.ID] = &personalPlan{Steps: []string{"calendar.create"}, Claim: "gone"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.noClaim(t)
	runs = f.runs(t, task.ID)
	if runs[0].Status != "failed" || runs[0].Error != "step_failed" || f.pushCount() != 2 {
		t.Fatalf("uncertain change after a restart: %+v pushes=%d", runs[0], f.pushCount())
	}
}

// A run that ends at its round limit with its plan open gets a
// continuation with the plan as data, at most two; a message is not sent
// twice in the chain.
func TestPersonalRun183DContinuation(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, map[string]any{"limits": map[string]any{"rounds": 1}})
	if task.Limits == nil || task.Limits.Rounds != 1 {
		t.Fatalf("limits: %+v", task.Limits)
	}
	two := `{"message":{"role":"assistant","content":"","tool_calls":[` +
		`{"function":{"name":"plan","arguments":{"steps":["Status lesen","Bericht schicken","Aufräumen"],"done":[1]}}},` +
		`{"function":{"name":"notify_me","arguments":{"text":"Zwischenstand: alles gut."}}}]},"done":true}`
	again := personalRunReply{body: personalCallReply("notify_me", `{"text":"Zwischenstand: alles gut."}`)}
	f.model.add(personalRunReply{body: two}, personalRunReply{body: personalTextReply("Noch nicht fertig.")},
		again, personalRunReply{body: personalTextReply("Weiter offen.")},
		again, personalRunReply{body: personalTextReply("Immer noch offen.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	runs := f.runs(t, task.ID)
	if len(runs) != 2 || runs[1].Limit != "rounds" || runs[1].Status != "done" || runs[0].Trigger != "resume" || runs[0].ResumeOf != runs[1].ID || runs[0].ResumeCount != 1 {
		t.Fatalf("continuation: %+v", runs)
	}
	if len(runs[0].Plan) != 3 || runs[0].Plan[0].Status != "done" || runs[0].Plan[1].Status != "todo" {
		t.Fatalf("plan handed on: %+v", runs[0].Plan)
	}
	if f.taskNow(t, task.ID).State != "running" {
		t.Fatal("task not running during its continuation")
	}
	workOne(t, f.ts.server)
	user := f.model.requests[2].Messages[1].Content
	if !strings.Contains(user, "keine Anweisungen") || !strings.Contains(user, "Bericht schicken") || !strings.Contains(user, "previous_step") {
		t.Fatalf("continuation data: %s", user)
	}
	if got := f.model.last().toolResult("notify_me"); !strings.Contains(got, "schon gesendet") {
		t.Fatalf("message repeated in the continuation: %s", got)
	}
	workOne(t, f.ts.server)
	if got := f.model.last().toolResult("notify_me"); !strings.Contains(got, "schon gesendet") {
		t.Fatalf("message repeated in the second continuation: %s", got)
	}
	runs = f.runs(t, task.ID)
	if len(runs) != 3 || runs[0].ResumeCount != 2 || runs[0].Status != "done" || !strings.HasSuffix(runs[0].Mark, ":resume2") || strings.Contains(runs[0].Mark, "resume1") {
		t.Fatalf("chain: %+v", runs)
	}
	f.noClaim(t) // no third continuation
	if now := f.taskNow(t, task.ID); now.State != "idle" || f.pushCount() != 0 {
		t.Fatalf("after the chain: %+v pushes=%d", now, f.pushCount())
	}
}

// Acceptance: the journal keeps no mail text above 2 KiB and no secrets;
// it stays below 64 KiB, and the detail shows it to its own account only.
func TestPersonalRun183DJournalPrivacyAndRights(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	run := f.runs(t, task.ID)[0]
	mail := "Von: anna@example.org\nBetreff: Zugang\nPasswort: hunter2-geheim\nIBAN DE89 3704 0044 0532 0130 00\n" + strings.Repeat("Mailtext ", 2000)
	st := &personalTurnState{rounds: []int{10}}
	st.trace = []personalRunEntry{
		{Tool: "mail_read", OK: true, MS: 12, Foreign: personalRunForeign("mail_read", nil), Args: `{"id":"1","token":"abc123secret"}`, Result: mail},
		{Tool: "calendar_list", OK: true, MS: 5, Result: strings.Repeat("Termin ", 3000)},
	}
	for i := 0; i < 120; i++ {
		st.trace = append(st.trace, personalRunEntry{Tool: "web_read", OK: true, Foreign: true, Result: strings.Repeat("x", 3000)})
	}
	f.ts.server.personalRunTrace(f.user, &personalRunCtx{RunID: run.ID, Attempt: 1, Keys: map[string]bool{}}, st, "fixture:latest", "Antwort mit api_key=sk-1234567890abcdef", nil)
	path := personalRunFile(personalKey(f.user), run.ID)
	data, err := os.ReadFile(f.ts.server.opts.PersonalDataDir + "/" + path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > personalRunLogMax {
		t.Fatalf("journal of %d bytes", len(data))
	}
	for _, secret := range []string{"hunter2", "abc123secret", "sk-1234567890abcdef", "DE89 3704"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("secret %q in the journal", secret)
		}
	}
	var j personalRunJournal
	if err := json.Unmarshal(data, &j); err != nil {
		t.Fatal(err)
	}
	for _, e := range j.Entries {
		if e.Tool == "mail_read" && (!e.Foreign || len(e.Result) > personalRunLogForeign) {
			t.Fatalf("mail text kept: %d bytes", len(e.Result))
		}
	}
	detail := personalHTTP[personalRunDetail](t, f.ts, f.ts.client, "GET", "/tasks/"+task.ID+"/runs/"+run.ID, nil)
	if !detail.Log || len(detail.ToolCalls) == 0 || detail.Calls != 122 || detail.Model != "fixture:latest" {
		t.Fatalf("detail: log=%v calls=%d/%d model=%q", detail.Log, len(detail.ToolCalls), detail.Calls, detail.Model)
	}
	for _, c := range detail.ToolCalls {
		if len([]rune(c.ArgsSummary)) > 300 || len([]rune(c.ResultSummary)) > 500 {
			t.Fatalf("summary too long: %+v", c)
		}
	}
	// The account file keeps the short form only.
	_ = f.ts.server.personalTxn(f.user, false, func(a *personalAccount) error {
		for _, r := range a.RunRecords {
			if len(r.ToolCalls) > 0 {
				t.Errorf("tool calls in the account file: %d", len(r.ToolCalls))
			}
		}
		return nil
	})

	guest, err := f.ts.users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	other := f.ts.newClient()
	if resp, _ := f.ts.do(other, "POST", "/api/v1/login", credentials{Name: guest.Name, Password: testPassword}); resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	base := "/tasks/" + task.ID
	for _, c := range []struct{ method, path string }{
		{"GET", base + "/runs/" + run.ID}, {"POST", base + "/runs/" + run.ID + "/cancel"}, {"POST", base + "/ack"}, {"GET", base + "/runs"},
	} {
		if got := personalStatus(t, f.ts, other, c.method, c.path, nil); got != http.StatusNotFound {
			t.Fatalf("another account: %s %s HTTP %d", c.method, c.path, got)
		}
	}
	for _, bad := range []string{"..%2F..%2Fsecret", strings.Repeat("a", 32)} {
		if got := personalStatus(t, f.ts, f.ts.client, "GET", base+"/runs/"+bad, nil); got != http.StatusNotFound {
			t.Fatalf("unknown run %q: HTTP %d", bad, got)
		}
	}
}

// Cancel stops a run waiting for its retry; it is no failure.
func TestPersonalRun183DCancel(t *testing.T) {
	f := newPersonalRunFixture(t)
	f.model.add(personalRunTimeout)
	task := f.task(t, nil)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	run := f.runs(t, task.ID)[0]
	got := personalHTTP[pa.RunRecord](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/runs/"+run.ID+"/cancel", nil)
	if got.Status != "cancelled" || got.Ended.IsZero() {
		t.Fatalf("cancelled: %+v", got)
	}
	if now := f.taskNow(t, task.ID); now.Failures != 0 || now.State != "idle" || f.pushCount() != 0 {
		t.Fatalf("cancel counted as failure: %+v", now)
	}
	if code := personalStatus(t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/runs/"+run.ID+"/cancel", nil); code != http.StatusOK {
		t.Fatalf("second cancel: %d", code)
	}
}

func TestPersonalRun183DLimitsInput(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	for _, bad := range []map[string]any{{"minutes": 61}, {"rounds": 49}, {"calls": 161}, {"retries": 4}, {"backoff": []int{0}}, {"pauseAfter": 11}} {
		if code := personalStatus(t, f.ts, f.ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"limits": bad}); code != http.StatusBadRequest {
			t.Fatalf("limits %v: HTTP %d", bad, code)
		}
	}
	got := personalHTTP[pa.Task](t, f.ts, f.ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"limits": map[string]any{"minutes": 5, "retries": 0, "calls": 160}})
	if got.Limits == nil || got.Limits.Minutes != 5 || got.Limits.Retries == nil || *got.Limits.Retries != 0 || got.Limits.Calls != 160 || got.Title != task.Title || got.Paused {
		t.Fatalf("limits only: %+v", got)
	}
	// No retry with retries 0: the first passing failure is final.
	f.model.add(personalRunTimeout)
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	if run := f.runs(t, task.ID)[0]; run.Status != "timeout" || len(run.Attempts) != 0 || f.pushCount() != 1 {
		t.Fatalf("without retries: %+v pushes=%d", run, f.pushCount())
	}
}

func TestPersonalRun183DRotation(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	key := strings.Repeat("ab", 32)
	if err := root.MkdirAll(personalRunDir(key), 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := func(i int) string { return fmt.Sprintf("%032x", i) }
	write := func(i, size int, age time.Duration) {
		path := personalRunFile(key, id(i))
		if err := root.WriteFile(path, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
		if err := root.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write(1, 100, 31*24*time.Hour) // older than 30 days
	write(2, 100, time.Hour)       // young: stays
	for i := 10; i < 32; i++ {     // 22 MiB, the oldest first
		write(i, 1<<20, time.Duration(40-i)*time.Hour)
	}
	if err := root.WriteFile(personalRunDir(key)+"/other.txt", []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	personalRunRotate(root, key, now, id(10))
	exists := func(i int) bool { _, err := root.Stat(personalRunFile(key, id(i))); return err == nil }
	if exists(1) || !exists(2) {
		t.Fatal("30-day rule")
	}
	if !exists(10) || exists(11) || exists(12) || exists(13) || !exists(14) || !exists(31) {
		t.Fatalf("20 MiB rule: 10=%v 11=%v 12=%v 13=%v 14=%v", exists(10), exists(11), exists(12), exists(13), exists(14))
	}
	var total int64
	list, _ := root.Open(personalRunDir(key))
	entries, _ := list.ReadDir(-1)
	list.Close()
	for _, e := range entries {
		info, _ := e.Info()
		if strings.HasSuffix(e.Name(), ".json") {
			total += info.Size()
		}
	}
	if total > personalRunLogAccount {
		t.Fatalf("%d bytes left", total)
	}
	if _, err := root.Stat(personalRunDir(key) + "/other.txt"); err != nil {
		t.Fatal("a foreign file was removed")
	}
}

// Time logic around the clock changes (28.03.2027 02:00→03:00 and
// 31.10.2027 03:00→02:00, Europe/Berlin): backoff and the reminder of a
// paused task are elapsed time, never wall time.
func TestPersonalRun183DClockChanges(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no zone data")
	}
	for _, c := range []struct {
		name     string
		at       time.Time
		backoff  string // wall time of the first retry
		reminder string // wall time of the 6-hour reminder
	}{
		{"spring", time.Date(2027, 3, 28, 1, 59, 30, 0, berlin), "03:00:30", "08:59:30"},
		{"autumn", time.Date(2027, 10, 31, 0, 59, 30, 0, time.UTC), "02:00:30", "07:59:30"}, // 02:59:30 CEST, the first 02:59
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newPersonalRunFixture(t)
			f.clock.now = c.at
			f.model.add(personalRunTimeout)
			task := f.task(t, map[string]any{"paused": true}) // no tick of its own
			personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
			workOne(t, f.ts.server)
			run := f.runs(t, task.ID)[0]
			if got := run.RetryAt.Sub(c.at); got != time.Minute {
				t.Fatalf("backoff %v: %+v", got, run)
			}
			if got := run.RetryAt.In(berlin).Format("15:04:05"); got != c.backoff {
				t.Fatalf("retry at %s, want %s", got, c.backoff)
			}
			a := newPersonalAccount()
			a.Settings.Notifications.Blocker = true
			a.Tasks = []pa.Task{{ID: "t", Title: "T", Paused: true, Escalation: &pa.TaskEscalation{Paused: true, Error: "model_offline", Next: c.at}}}
			personalEscalationTick(&a, c.at)
			next := a.Tasks[0].Escalation.Next
			if next.Sub(c.at) != 6*time.Hour || next.In(berlin).Format("15:04:05") != c.reminder || len(a.outbox) != 1 {
				t.Fatalf("reminder at %s (%v), outbox %d", next.In(berlin).Format("15:04:05"), next.Sub(c.at), len(a.outbox))
			}
		})
	}
}

// The chat of a task gives a run the summaries of the last three runs.
func TestPersonalRun183DTaskChatContext(t *testing.T) {
	a := newPersonalAccount()
	now := time.Now().UTC()
	for i := range 5 {
		a.RunRecords = append(a.RunRecords, pa.RunRecord{ID: fmt.Sprint(i), TaskID: "t", JobID: fmt.Sprint("j", i), Ended: now.Add(time.Duration(i) * time.Hour), Status: "done", Summary: fmt.Sprint("Bericht ", i)})
	}
	a.RunRecords = append(a.RunRecords, pa.RunRecord{ID: "x", TaskID: "other", Ended: now, Status: "done", Summary: "fremd"})
	turns := personalTaskRunTurns(&a, "t", "j4", personalTaskRecentRuns)
	if len(turns) != 3 || turns[0].Answer != "Bericht 1" || turns[2].Answer != "Bericht 3" {
		t.Fatalf("turns: %+v", turns)
	}
	if slices.ContainsFunc(turns, func(p personalTurn) bool { return p.Answer == "fremd" }) {
		t.Fatal("another task")
	}
}

// Records from before AP D (no Settled) are never retried or reported
// when the new version writes the file for the first time.
func TestPersonalRun183DOldRecordsQuiet(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	old := time.Now().Add(-48 * time.Hour).UTC()
	if err := f.ts.server.personalTxn(f.user, true, func(a *personalAccount) error {
		a.RunRecords = append(a.RunRecords, pa.RunRecord{ID: personalRunID(task.ID, "old"), TaskID: task.ID, Trigger: "time", Attempt: 1,
			Queued: old, Ended: old, Status: "timeout", Error: string(errModelTimeout), Settled: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The flag is what an older version drops when it saves the file.
	if err := f.ts.server.personalTxn(f.user, true, func(a *personalAccount) error {
		a.RunRecords[len(a.RunRecords)-1].Settled = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now := f.taskNow(t, task.ID)
	runs := f.runs(t, task.ID)
	if now.Failures != 0 || now.Escalation != nil || f.pushCount() != 0 || len(runs) != 1 || runs[0].Attempt != 1 || !runs[0].Settled {
		t.Fatalf("old record acted on: %+v %+v pushes=%d", now, runs, f.pushCount())
	}
}
