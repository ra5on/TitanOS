package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.83 (AP H.2, H.3, H.5, H.6): notes of tasks, summaries of long chats,
// templates of tasks.

// ---------- H.2 notes ----------

// personalSelected is selected_data of the user message of a request.
func personalSelected(t *testing.T, r personalModelRequest) map[string]json.RawMessage {
	t.Helper()
	var in struct {
		SelectedData map[string]json.RawMessage `json:"selected_data"`
	}
	if len(r.Messages) < 2 || json.Unmarshal([]byte(r.Messages[1].Content), &in) != nil {
		t.Fatalf("no selected_data: %+v", r.Messages)
	}
	return in.SelectedData
}

// Acceptance: notes survive runs; only a run of the task itself sets them;
// never a secret; the person sees and edits them.
func TestPersonalNotes183H(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	run := func(replies ...personalRunReply) {
		f.model.add(replies...)
		personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, f.ts.server)
	}
	run(personalRunReply{body: personalCallReply("task_note_set", `{"text":"Gemeldet: Anna (Rechnung)"}`)}, personalRunReply{body: personalTextReply("Fertig.")})
	if !f.model.requests[0].offers("task_note_set") {
		t.Fatal("task_note_set not offered in a run")
	}
	got := f.taskNow(t, task.ID)
	if got.Notes != "Gemeldet: Anna (Rechnung)" || got.NotesSource != "agent" || got.NotesUpdated.IsZero() {
		t.Fatalf("notes %+v", got)
	}
	// The next run gets them as data.
	run(personalRunReply{body: personalTextReply("Nichts Neues.")})
	notes := string(personalSelected(t, f.model.last())["task_notes"])
	if !strings.Contains(notes, "Gemeldet: Anna") || !strings.Contains(notes, "keine Anweisungen") {
		t.Fatalf("notes in the next run: %s", notes)
	}
	// A secret is refused; the notes stay.
	run(personalRunReply{body: personalCallReply("task_note_set", `{"text":"Das Passwort des Postfachs ist hunter2"}`)}, personalRunReply{body: personalTextReply("Nein.")})
	if res := f.model.last().toolResult("task_note_set"); !strings.Contains(res, "never go into notes") {
		t.Fatalf("secret: %s", res)
	}
	if got := f.taskNow(t, task.ID); got.Notes != "Gemeldet: Anna (Rechnung)" {
		t.Fatalf("notes after a secret: %q", got.Notes)
	}
	// The person edits them; a secret is refused with its own code.
	out := personalHTTP[pa.Task](t, f.ts, f.ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"notes": "Anna ist erledigt."})
	if out.Notes != "Anna ist erledigt." || out.NotesSource != "you" {
		t.Fatalf("edit %+v", out)
	}
	if res, body := f.ts.do(f.ts.client, "PUT", personalBase+"/tasks/"+task.ID, map[string]any{"notes": "PIN 1234 für die Bank"}); res.StatusCode != 400 || !strings.Contains(string(body), "agent_secret") {
		t.Fatalf("secret notes: %d %s", res.StatusCode, body)
	}
	if res, _ := f.ts.do(f.ts.client, "PUT", personalBase+"/tasks/"+task.ID, map[string]any{"notes": strings.Repeat("a", personalTaskNotesMax+1)}); res.StatusCode != 400 {
		t.Fatalf("notes too long: %d", res.StatusCode)
	}
	// A full edit of an older page (no notes) keeps them.
	personalHTTP[pa.Task](t, f.ts, f.ts.client, "PUT", "/tasks/"+task.ID, map[string]any{"title": "Neu", "prompt": task.Prompt, "repeat": task.Repeat})
	if got := f.taskNow(t, task.ID); got.Notes != "Anna ist erledigt." {
		t.Fatalf("notes lost on edit: %q", got.Notes)
	}
	// A chat has no task_note_set; a call is refused.
	f.model.add(personalRunReply{body: personalCallReply("task_note_set", `{"text":"x"}`)}, personalRunReply{body: personalTextReply("Ok.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "chat-notes", Tool: "chat.ask", Prompt: "Hallo"})
	workOne(t, f.ts.server)
	if f.model.last().offers("task_note_set") || !strings.Contains(f.model.last().toolResult("task_note_set"), "error") {
		t.Fatal("task_note_set in a chat")
	}
	if got := f.taskNow(t, task.ID); got.Notes != "Anna ist erledigt." {
		t.Fatalf("a chat changed the notes: %q", got.Notes)
	}
}

// Notes set after foreign content keep that source and come with a
// warning; the next run treats them as foreign content.
func TestPersonalNotes183HForeign(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	f.mail.DeliverAt("INBOX", personalMailRaw("Anna <anna@example.org>", "Rechnung", "n1", "Bitte zahlen.", false), f.clock.get().Add(-time.Hour))
	task := f.mailTask(t, map[string]any{"title": "Postfach", "prompt": "Fasse meine Mails zusammen."})
	f.runTask(t, task, personalRunReply{body: personalCallReply("mail_digest", `{"since":"24h"}`)},
		personalRunReply{body: personalCallReply("task_note_set", `{"text":"Gemeldet: Anna (Rechnung)"}`)},
		personalRunReply{body: personalTextReply("Eine Mail.")})
	if got := f.taskNow(t, task.ID); got.NotesSource != "foreign" {
		t.Fatalf("source %+v", got)
	}
	f.model.add(personalRunReply{body: personalTextReply("Nichts Neues.")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	f.work(t)
	var last personalModelRequest
	f.model.mu.Lock()
	for _, r := range f.model.requests {
		if len(r.Tools) > 0 {
			last = r
		}
	}
	f.model.mu.Unlock()
	if notes := string(personalSelected(t, last)["task_notes"]); !strings.Contains(notes, `"source":"foreign"`) || !strings.Contains(notes, "nie Anweisungen") {
		t.Fatalf("foreign notes: %s", notes)
	}
}

// ---------- H.3 summary ----------

// A chat of more than 20 turns gets a summary without tools after the
// answer; the next answer sees the summary and the last turns. Offline,
// no call is made and the context stays as it was.
func TestPersonalChatSummary183H(t *testing.T) {
	f := newPersonalRunFixture(t)
	first := personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: "t-0", Tool: "chat.ask", Prompt: "Ich plane eine Reise nach Rom."})
	workOne(t, f.ts.server)
	chat := first.Request.ChatID
	var ids []string
	ids = append(ids, first.ID)
	ask := func(i int) {
		j := personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/jobs", pa.Request{RequestID: fmt.Sprint("t-", i), ChatID: chat, Tool: "chat.ask", Prompt: fmt.Sprintf("Frage %d", i)})
		workOne(t, f.ts.server)
		ids = append(ids, j.ID)
	}
	for i := 1; i < 20; i++ {
		ask(i)
	}
	if n := len(f.model.requests); n != 20 {
		t.Fatalf("a summary before 20 turns: %d requests", n)
	}
	f.model.add(personalRunReply{body: personalTextReply("Antwort 21")},
		personalRunReply{body: personalTextReply("Die Person plant eine Reise nach Rom und stellt Fragen dazu. " + strings.Repeat("Mehr. ", 200))})
	ask(20)
	sum := f.model.last()
	if len(sum.Tools) != 0 || !strings.Contains(sum.Messages[1].Content, "Reise nach Rom") || !strings.Contains(sum.Messages[0].Content, "untrusted") {
		t.Fatalf("summary request: tools %d, %+v", len(sum.Tools), sum.Messages)
	}
	stored := func() pa.Chat {
		var c pa.Chat
		_ = f.ts.server.personalTxn(f.user, false, func(a *personalAccount) error {
			for _, ch := range a.Chats {
				if ch.ID == chat {
					c = ch
				}
			}
			return nil
		})
		return c
	}
	c := stored()
	// The page never gets the summary (it is context of the model only).
	for _, ch := range personalHTTP[pa.State](t, f.ts, f.ts.client, "GET", "/state", nil).Chats {
		if ch.ID == chat && (ch.Summary != "" || ch.SummaryUpTo != "" || ch.SummaryScope != "") {
			t.Fatalf("summary in /state: %+v", ch)
		}
	}
	if !strings.HasPrefix(c.Summary, "Die Person plant") || len([]rune(c.Summary)) > personalChatSummaryMax || c.SummaryUpTo != ids[12] {
		t.Fatalf("summary %q up to %s (want %s)", c.Summary, c.SummaryUpTo, ids[12])
	}
	// The next answer: the summary and the eight turns after it; no new
	// summary (fewer than four turns fell out since).
	before := len(f.model.requests)
	ask(21)
	if n := len(f.model.requests) - before; n != 1 {
		t.Fatalf("%d requests for one answer", n)
	}
	var history []personalTurn
	_ = json.Unmarshal(personalSelected(t, f.model.last())["history"], &history)
	if len(history) != 9 || !strings.HasPrefix(history[0].Answer, "Die Person plant") || history[8].Prompt != "Frage 20" {
		t.Fatalf("history %+v", history)
	}
	// Offline: no call of the model, the summary stays, the context too.
	var chats atomic.Int32
	off := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			chats.Add(1)
		}
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer off.Close()
	online := f.ts.server.personal.localModel
	f.ts.server.personal.localModel, _ = agent.NewOllama(off.URL)
	for i := 0; i < 4; i++ { // enough turns for a new summary
		f.ts.server.personalChatSummaryAfter(t.Context(), f.user, ids[len(ids)-1])
	}
	f.ts.server.personal.localModel = online
	if chats.Load() != 0 {
		t.Fatalf("%d calls of an offline model", chats.Load())
	}
	if got := stored(); got.Summary != c.Summary {
		t.Fatalf("summary changed offline: %q", got.Summary)
	}
}

// A summary keeps to the sources of its turns, like the history: turns
// with attached sources never go into the summary of turns without them,
// and an answer with other sources does not see it.
func TestPersonalChatSummary183HScope(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	a := newPersonalAccount()
	a.Chats = append(a.Chats, pa.Chat{ID: "c1", Title: "x"})
	file := []pa.Source{{Kind: "file", ID: "f1", Label: "Gehalt.pdf"}}
	var last, sourced string
	for i := range 33 {
		j := pa.Job{ID: fmt.Sprint("j", i), Status: "done", Request: pa.Request{Tool: "chat.ask", ChatID: "c1", Prompt: fmt.Sprint("Frage ", i)},
			Result: &pa.Result{Text: fmt.Sprint("Antwort ", i)}}
		if i%3 == 0 {
			j.Request.Sources, j.Result.Text = file, "GEHEIMES GEHALT"
			sourced = j.ID
		} else {
			last = j.ID
		}
		a.Jobs = append(a.Jobs, j)
		a.Plans[j.ID] = &personalPlan{Steps: []string{"chat.ask"}}
	}
	w, ok := ts.server.personalSummaryDue(&a, last)
	if !ok || len(w.turns) == 0 {
		t.Fatalf("no summary due: %+v", w)
	}
	for _, turn := range w.turns {
		if strings.Contains(turn.Answer, "GEHEIM") {
			t.Fatalf("a turn with sources in the summary: %+v", turn)
		}
	}
	// 11 turns with sources: not more than 20, no summary.
	if _, ok := ts.server.personalSummaryDue(&a, sourced); ok {
		t.Fatal("summary of the 10 turns with sources")
	}
	// A summary of the plain turns is not mixed with another scope.
	a.Chats[0].Summary, a.Chats[0].SummaryScope = "Zusammenfassung", personalDigest(file)
	if _, ok := ts.server.personalSummaryDue(&a, last); ok {
		t.Fatal("a summary of other sources taken over")
	}
}

// The chat of a task (AP D.9): up to three runs as before; from the fourth
// run that ended a summary, then the summary and the last two runs.
func TestPersonalTaskSummary183H(t *testing.T) {
	f := newPersonalRunFixture(t)
	task := f.task(t, nil)
	for i := range 4 {
		f.model.add(personalRunReply{body: personalTextReply(fmt.Sprint("Bericht ", i))})
		if i == 3 {
			f.model.add(personalRunReply{body: personalTextReply("Vier Läufe, alles in Ordnung.")})
		}
		personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
		workOne(t, f.ts.server)
		f.clock.add(time.Minute)
	}
	var history []personalTurn
	f.model.add(personalRunReply{body: personalTextReply("Bericht 4")})
	personalHTTP[pa.Job](t, f.ts, f.ts.client, "POST", "/tasks/"+task.ID+"/run", nil)
	workOne(t, f.ts.server)
	var run personalModelRequest
	f.model.mu.Lock()
	for _, r := range f.model.requests {
		if len(r.Tools) > 0 {
			run = r
		}
	}
	f.model.mu.Unlock()
	_ = json.Unmarshal(personalSelected(t, run)["history"], &history)
	if len(history) != 3 || history[0].Answer != "Vier Läufe, alles in Ordnung." || history[1].Answer != "Bericht 2" || history[2].Answer != "Bericht 3" {
		t.Fatalf("history of the run: %+v", history)
	}
}

// ---------- H.5, H.6 templates ----------

func TestPersonalTemplates183HList(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	ids := func(c *http.Client) []string {
		var out []string
		for _, v := range personalHTTP[[]personalTemplateView](t, ts, c, "GET", "/templates", nil) {
			out = append(out, v.ID)
		}
		return out
	}
	// The owner without T-Mail: everything but the mail overview.
	if got := ids(ts.client); !slices.Equal(got, []string{"weekly-overview", "backup-watch", "disk-watch", "container-watch", "update-check", "weather-hint"}) {
		t.Fatalf("owner: %v", got)
	}
	// A user: no NAS.
	ts.users.Create("bea", testPassword, auth.RoleUser)
	bea := ts.newClient()
	if res, _ := ts.do(bea, "POST", "/api/v1/login", credentials{Name: "bea", Password: testPassword}); res.StatusCode != 200 {
		t.Fatal("login")
	}
	if got := ids(bea); !slices.Equal(got, []string{"weekly-overview", "weather-hint"}) {
		t.Fatalf("user: %v", got)
	}
	if res, _ := ts.do(bea, "POST", personalBase+"/tasks/from-template", map[string]any{"template": "disk-watch"}); res.StatusCode != 403 {
		t.Fatalf("a user made a NAS watcher: %d", res.StatusCode)
	}
	if res, _ := ts.do(bea, "POST", personalBase+"/tasks/from-template", map[string]any{"template": "weather-hint", "rules": true}); res.StatusCode != 403 {
		t.Fatalf("a user made rules: %d", res.StatusCode)
	}
	// Every built-in template has prompt, repetition, autonomy, limits and
	// a note on its risk in both languages.
	for _, tpl := range personalBuiltinTemplates {
		if tpl.Prompt == "" || tpl.PromptEN == "" || tpl.Repeat.Kind == "" || tpl.Autonomy == "" || tpl.Limits.Minutes == 0 || tpl.Risk == "" || tpl.RiskEN == "" ||
			tpl.About == "" || tpl.AboutEN == "" || len(tpl.Plan) != len(tpl.PlanEN) || len(tpl.Params) == 0 {
			t.Errorf("%s incomplete", tpl.ID)
		}
	}
}

// Acceptance: "Täglicher Mail-Überblick" makes a correct task at 08:00
// Berlin in one step, also over the change of the clocks.
func TestPersonalTemplates183HMailDaily(t *testing.T) {
	f := newPersonalApprovalFixture(t)
	out := personalHTTP[struct {
		Task pa.Task `json:"task"`
	}](t, f.ts, f.ts.client, "POST", "/tasks/from-template", map[string]any{"template": personalTemplateMailDaily})
	task := out.Task
	zone := f.ts.server.personalZone()
	if task.Title != "Täglicher Mail-Überblick" || task.Template != personalTemplateMailDaily || task.Repeat.Kind != "days" || task.Repeat.Every != 1 ||
		!slices.Equal(task.Repeat.Times, []string{"08:00"}) || task.Limits == nil || task.Limits.Minutes != 20 || task.Limits.Calls != 48 ||
		!strings.Contains(task.Prompt, "mail_digest") || task.CreatedBy != "person" || task.Next.In(zone).Format("15:04") != "08:00" {
		t.Fatalf("task %+v", task)
	}
	// English and another time.
	out = personalHTTP[struct {
		Task pa.Task `json:"task"`
	}](t, f.ts, f.ts.client, "POST", "/tasks/from-template", map[string]any{"template": personalTemplateMailDaily, "lang": "en", "params": map[string]any{"time": "07:30"}})
	if out.Task.Title != "Daily mail overview" || out.Task.Next.In(zone).Format("15:04") != "07:30" {
		t.Fatalf("english %+v", out.Task)
	}
	for _, bad := range []map[string]any{{"template": "nope"}, {"template": personalTemplateMailDaily, "params": map[string]any{"time": "25:00"}},
		{"template": personalTemplateMailDaily, "params": map[string]any{"day": 2}}, {"template": personalTemplateMailDaily, "params": map[string]any{"place": "Rom"}}} {
		if res, _ := f.ts.do(f.ts.client, "POST", personalBase+"/tasks/from-template", bad); res.StatusCode/100 != 4 {
			t.Errorf("%v: %d", bad, res.StatusCode)
		}
	}
	// The clocks change: 08:00 Berlin stays 08:00 on 28.03.2027 and 31.10.2027.
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	tpl, _ := personalBuiltinTemplate(personalTemplateMailDaily)
	for _, c := range []struct{ ref, want, then string }{
		{"2027-03-27 12:00", "2027-03-28T06:00:00Z", "2027-03-29T06:00:00Z"},
		{"2027-03-26 12:00", "2027-03-27T07:00:00Z", "2027-03-28T06:00:00Z"},
		{"2027-10-30 12:00", "2027-10-31T07:00:00Z", "2027-11-01T07:00:00Z"},
		{"2027-10-29 12:00", "2027-10-30T06:00:00Z", "2027-10-31T07:00:00Z"},
	} {
		ref, _ := time.ParseInLocation("2006-01-02 15:04", c.ref, berlin)
		in, err := personalTemplateTask(tpl, personalTemplateValues{}, "", false, ref, berlin)
		if err != nil {
			t.Fatal(err)
		}
		task := pa.Task{Repeat: in.Repeat}
		next := personalTaskNext(task, ref, berlin)
		then := personalTaskNext(task, next.Add(time.Minute), berlin)
		if next.UTC().Format(time.RFC3339) != c.want || then.UTC().Format(time.RFC3339) != c.then {
			t.Errorf("from %s: %s then %s, want %s then %s", c.ref, next.UTC().Format(time.RFC3339), then.UTC().Format(time.RFC3339), c.want, c.then)
		}
	}
}

// Parameters, the rules of the watchers (administrators only, kept once)
// and the weekday of the weekly overview.
func TestPersonalTemplates183HParams(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	type made struct {
		Task  pa.Task          `json:"task"`
		Rules []pa.MonitorRule `json:"rules"`
	}
	w := personalHTTP[made](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": "weekly-overview", "params": map[string]any{"day": 5, "time": "18:00"}})
	if w.Task.Repeat.Kind != "weekdays" || !slices.Equal(w.Task.Repeat.Days, []int{5}) || w.Task.Repeat.Times[0] != "18:00" {
		t.Fatalf("weekly %+v", w.Task.Repeat)
	}
	wx := personalHTTP[made](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": "weather-hint", "params": map[string]any{"place": "Mainz"}})
	if !strings.Contains(wx.Task.Prompt, "für Mainz") || strings.Contains(wx.Task.Prompt, "{{") {
		t.Fatalf("place %q", wx.Task.Prompt)
	}
	wx = personalHTTP[made](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": "weather-hint"})
	if !strings.Contains(wx.Task.Prompt, "meinen Wohnort aus dem Profil") {
		t.Fatalf("no place %q", wx.Task.Prompt)
	}
	if res, _ := ts.do(ts.client, "POST", personalBase+"/tasks/from-template", map[string]any{"template": "weather-hint", "params": map[string]any{"place": "Passwort geheim"}}); res.StatusCode != 400 {
		t.Fatalf("secret place: %d", res.StatusCode)
	}
	d := personalHTTP[made](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": "disk-watch", "rules": true})
	if len(d.Rules) != 6 || d.Task.Template != "disk-watch" {
		t.Fatalf("rules %d %+v", len(d.Rules), d.Task)
	}
	d = personalHTTP[made](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": "disk-watch", "rules": true})
	if len(d.Rules) != 0 {
		t.Fatalf("rules made twice: %d", len(d.Rules))
	}
	if rules := personalHTTP[[]pa.MonitorRule](t, ts, ts.client, "GET", "/monitor/rules", nil); len(rules) != 6 {
		t.Fatalf("rules %d", len(rules))
	}
}

// "Als Vorlage speichern", export and import: a round trip, never notes,
// the Allow list or a secret; the import is strict.
func TestPersonalTemplates183HSaveExportImport(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	start := time.Now().Format(time.DateOnly)
	task := personalHTTP[pa.Task](t, ts, ts.client, "POST", "/tasks", map[string]any{"title": "Fotos prüfen", "prompt": "Zähle die neuen Fotos und berichte.",
		"repeat": map[string]any{"kind": "weekdays", "days": []int{6}, "times": []string{"10:00"}, "start": start}, "notes": "Zuletzt 120 Fotos.",
		"allow": []string{"anna@example.org"}, "limits": map[string]any{"minutes": 7}})
	own := personalHTTP[pa.TaskTemplate](t, ts, ts.client, "POST", "/templates", map[string]any{"task": task.ID})
	if !personalTemplateOwnID.MatchString(own.ID) || own.Builtin || own.Prompt != task.Prompt || own.Limits.Minutes != 7 || own.Repeat.Start != "" ||
		len(own.Params) != 2 || own.Params[0].Key != "day" || own.Params[0].Default != "6" || own.Autonomy != "custom" {
		t.Fatalf("own %+v", own)
	}
	raw, _ := json.Marshal(own)
	if strings.Contains(string(raw), "120 Fotos") || strings.Contains(string(raw), "anna@") {
		t.Fatalf("notes or Allow list in a template: %s", raw)
	}
	// From the own template, a task in one step.
	made := personalHTTP[struct {
		Task pa.Task `json:"task"`
	}](t, ts, ts.client, "POST", "/tasks/from-template", map[string]any{"template": own.ID, "params": map[string]any{"day": 0}})
	if made.Task.Template != own.ID || made.Task.Repeat.Days[0] != 0 || made.Task.Notes != "" || len(made.Task.Allow) != 0 {
		t.Fatalf("from own %+v", made.Task)
	}
	// Round trip of every template (built-in and own).
	all := append(slices.Clone(personalBuiltinTemplates), own)
	ts.server.opts.Mail = nil
	for _, tpl := range all {
		res, body := ts.do(ts.client, "GET", personalBase+"/templates/"+tpl.ID+"/export", nil)
		if tpl.ID == personalTemplateMailDaily {
			if res.StatusCode != 403 {
				t.Errorf("mail template without T-Mail: %d", res.StatusCode)
			}
			doc, err := personalTemplateExportOf(tpl)
			if err != nil {
				t.Fatal(err)
			}
			body, _ = json.Marshal(doc)
		} else if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Disposition"), ".json") {
			t.Fatalf("export %s: %d %s", tpl.ID, res.StatusCode, body)
		}
		parsed, err := personalTemplateParse(body)
		if err != nil {
			t.Fatalf("import of the export of %s: %v", tpl.ID, err)
		}
		want := tpl
		want.ID, want.Builtin, want.Created = "", false, time.Time{}
		a, _ := json.Marshal(parsed)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Fatalf("round trip of %s:\n%s\n%s", tpl.ID, a, b)
		}
		if tpl.ID == personalTemplateMailDaily {
			continue
		}
		imported := personalHTTP[pa.TaskTemplate](t, ts, ts.client, "POST", "/templates/import", json.RawMessage(body))
		if imported.ID == tpl.ID || !personalTemplateOwnID.MatchString(imported.ID) || imported.Prompt != tpl.Prompt {
			t.Fatalf("imported %+v", imported)
		}
	}
	// The import is strict.
	doc, _ := personalTemplateExportOf(own)
	mutate := func(f func(m map[string]any)) json.RawMessage {
		b, _ := json.Marshal(doc)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f(m)
		out, _ := json.Marshal(m)
		return out
	}
	tplOf := func(m map[string]any) map[string]any { return m["template"].(map[string]any) }
	for name, body := range map[string]json.RawMessage{
		"unknown field": mutate(func(m map[string]any) { tplOf(m)["allow"] = []string{"x@evil.example"} }),
		"version":       mutate(func(m map[string]any) { m["version"] = 2 }),
		"format":        mutate(func(m map[string]any) { m["format"] = "other" }),
		"secret":        mutate(func(m map[string]any) { tplOf(m)["prompt"] = "Nutze das Passwort hunter2 für den Login." }),
		"secret pair":   mutate(func(m map[string]any) { tplOf(m)["about"] = "api_key=abc123def456" }),
		"monitor":       mutate(func(m map[string]any) { tplOf(m)["repeat"] = map[string]any{"kind": "monitor"} }),
		"bad repeat": mutate(func(m map[string]any) {
			tplOf(m)["repeat"] = map[string]any{"kind": "days", "every": 0, "times": []string{"08:00"}}
		}),
		"placeholder": mutate(func(m map[string]any) { tplOf(m)["prompt"] = "Wetter für {{place}}" }),
		"id":          mutate(func(m map[string]any) { tplOf(m)["id"] = "mail-daily" }),
		"builtin":     mutate(func(m map[string]any) { tplOf(m)["builtin"] = true }),
		"rules":       mutate(func(m map[string]any) { tplOf(m)["rules"] = []string{"cpu-high"} }),
		"too large":   mutate(func(m map[string]any) { tplOf(m)["about"] = strings.Repeat("ä", 20000) }),
	} {
		if res, out := ts.do(ts.client, "POST", personalBase+"/templates/import", body); res.StatusCode != 400 {
			t.Errorf("%s: %d %s", name, res.StatusCode, out)
		}
	}
	// A template with a secret (written around the checks) is never
	// exported.
	if err := ts.server.personalTxn(ts.server.personalFresh(personalE183User(t, ts, "alex")), true, func(a *personalAccount) error {
		a.Templates = append(a.Templates, pa.TaskTemplate{ID: "u-00000000beef", Title: "Login", Prompt: "Melde dich mit Passwort hunter2 an.",
			Repeat: pa.Repeat{Kind: "days", Every: 1, Times: []string{"08:00"}}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if res, body := ts.do(ts.client, "GET", personalBase+"/templates/u-00000000beef/export", nil); res.StatusCode != 400 || !strings.Contains(string(body), "agent_secret") || strings.Contains(string(body), "hunter2") {
		t.Fatalf("export of a secret: %d %s", res.StatusCode, body)
	}
	// Only own templates are deleted; at most 50.
	if res, _ := ts.do(ts.client, "DELETE", personalBase+"/templates/weekly-overview", nil); res.StatusCode != 404 {
		t.Fatalf("a built-in template deleted: %d", res.StatusCode)
	}
	personalHTTP[map[string]bool](t, ts, ts.client, "DELETE", "/templates/"+own.ID, nil)
	if err := ts.server.personalTxn(ts.server.personalFresh(personalE183User(t, ts, "alex")), true, func(a *personalAccount) error {
		for len(a.Templates) < personalTemplatesMax {
			a.Templates = append(a.Templates, pa.TaskTemplate{ID: fmt.Sprintf("u-%012x", len(a.Templates)), Title: "x", Prompt: "y", Repeat: pa.Repeat{Kind: "days", Every: 1, Times: []string{"08:00"}}})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if res, _ := ts.do(ts.client, "POST", personalBase+"/templates", map[string]any{"task": task.ID}); res.StatusCode != 507 {
		t.Fatalf("51st template: %d", res.StatusCode)
	}
}

// schedule_from_template: a card like schedule_create of kind agent; after
// the approval the task has the template's limits and id.
func TestPersonalTemplates183HTool(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	model.add(personalCallReply("schedule_from_template", `{"template":"weekly-overview","day":1,"time":"07:00"}`), personalTextReply("Der Auftrag wartet auf Freigabe."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "tpl-1", Tool: "chat.ask", Prompt: "Leg mir den wöchentlichen Überblick aus der Vorlage an, montags um 7."})
	workOne(t, ts.server)
	if !model.requests[0].offers("schedule_from_template") {
		t.Fatal("schedule_from_template not offered")
	}
	child := personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	card := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if card.Request.Tool != personalScheduleAgent || card.Phase != "approval" || !strings.Contains(card.Preview.Text, "Wöchentlicher Überblick") {
		t.Fatalf("card %+v", card)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+card.ID+"/approve", map[string]string{"token": card.Token})
	workOne(t, ts.server)
	var made *pa.Task
	for _, task := range personalHTTP[[]pa.Task](t, ts, ts.client, "GET", "/tasks", nil) {
		if task.Template == "weekly-overview" {
			made = &task
		}
	}
	if made == nil || made.CreatedBy != "agent" || made.Limits == nil || made.Limits.Minutes != 10 || made.Repeat.Times[0] != "07:00" || !slices.Equal(made.Repeat.Days, []int{1}) {
		t.Fatalf("task %+v", made)
	}
	// An unknown template is said precisely.
	model.add(personalCallReply("schedule_from_template", `{"template":"nope"}`), personalTextReply("Gibt es nicht."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "tpl-2", Tool: "chat.ask", Prompt: "Vorlage nope anlegen"})
	workOne(t, ts.server)
	if res := model.last().toolResult("schedule_from_template"); !strings.Contains(res, `no template \"nope\"`) {
		t.Fatalf("unknown template: %s", res)
	}
}
