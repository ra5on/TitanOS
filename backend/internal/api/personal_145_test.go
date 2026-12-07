package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/pim/tasks"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.45 "Der Agent kann alles" (owner 28.11.2026: "der konnte mir keinen
// Kalendereintrag erstellen" and "keinen Zugriff auf Echtzeitdaten …
// Wetter"). The model, the search and the web page are fixtures; the
// calendar store, the rights, the broker and its approvals are real.

type personalModelRequest struct {
	Tools []struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"function"`
	} `json:"tools"`
	Messages []struct {
		Role     string `json:"role"`
		Content  string `json:"content"`
		ToolName string `json:"tool_name"`
	} `json:"messages"`
}

func (r personalModelRequest) offers(name string) bool {
	return slices.ContainsFunc(r.Tools, func(t struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"function"`
	}) bool {
		return t.Function.Name == name
	})
}

// toolResult is the content of the last tool message of a request.
func (r personalModelRequest) toolResult(name string) string {
	for i := len(r.Messages) - 1; i >= 0; i-- {
		if m := r.Messages[i]; m.Role == "tool" && m.ToolName == name {
			return m.Content
		}
	}
	return ""
}

type personalFakeModel struct {
	mu       sync.Mutex
	replies  []string
	requests []personalModelRequest
}

func (f *personalFakeModel) last() personalModelRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return personalModelRequest{}
	}
	return f.requests[len(f.requests)-1]
}

func (f *personalFakeModel) add(replies ...string) {
	f.mu.Lock()
	f.replies = append(f.replies, replies...)
	f.mu.Unlock()
}

func personalCallReply(name, args string) string {
	return `{"message":{"role":"assistant","content":"","tool_calls":[{"function":{"name":"` + name + `","arguments":` + args + `}}]},"done":true}`
}

func personalTextReply(text string) string {
	b, _ := json.Marshal(text)
	return `{"message":{"role":"assistant","content":` + string(b) + `},"done":true}`
}

func personalModelServer(t *testing.T, ts *testServer) *personalFakeModel {
	t.Helper()
	f := &personalFakeModel{}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"fixture:latest"}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion","tools"],"model_info":{"general.architecture":"llama"}}`)
		case "/api/chat":
			var req personalModelRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			f.mu.Lock()
			f.requests = append(f.requests, req)
			reply := personalTextReply("Fertig.")
			if len(f.replies) > 0 {
				reply, f.replies = f.replies[0], f.replies[1:]
			}
			f.mu.Unlock()
			io.WriteString(w, reply)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(h.Close)
	ts.server.personal.localModel, _ = agent.NewOllama(h.URL)
	return f
}

func personalAgentFixture(t *testing.T) (*testServer, *pimstore.Store) {
	t.Helper()
	pim, _, _ := pimTestStore(t)
	ts := newTestServerWith(t, func(o *Options) {
		o.PIM = pim
		o.PersonalDataDir = t.TempDir()
		users, store := o.Users, o.Store
		pim.Account = func(name string) (time.Time, bool) {
			u, ok := users.Get(name)
			return u.Created, ok
		}
		pim.ReadMark = func(account string) ([]byte, error) { return store.Read("users/" + account + "/pim.json") }
		pim.WriteMark = func(account string, data []byte) error { return store.Write("users/"+account+"/pim.json", data) }
		notesTestOptions(t, o) // 1.56: Notizen installed
	})
	ts.setup()
	if _, err := pim.CreateCollection(pimstore.Calendar, "alex", "privat", pimstore.Meta{Name: "Privat"}); err != nil {
		t.Fatal(err)
	}
	return ts, pim
}

func personalJobsOf(t *testing.T, ts *testServer, client *http.Client) []pa.Job {
	t.Helper()
	return personalHTTP[pa.State](t, ts, client, "GET", "/state", nil).Jobs
}

func personalChild(t *testing.T, ts *testServer, parent string) pa.Job {
	t.Helper()
	for _, j := range personalJobsOf(t, ts, ts.client) {
		if j.Parent == parent {
			return j
		}
	}
	t.Fatal("no job proposed by", parent)
	return pa.Job{}
}

// The owner's case: "Trag morgen um 10 Zahnarzt ein" ends with a real
// event in the calendar store – after the person approved the card, never
// before, and never by another account.
func TestPersonalAgentCreatesEventAfterApproval(t *testing.T) {
	ts, pim := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	model.add(personalCallReply("calendar_create", `{"title":"Zahnarzt","start":"2026-12-01T10:00","duration":45,"calendar":"Privat"}`),
		personalTextReply("Ich habe den Termin vorbereitet – bitte freigeben."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "event-1", Tool: "chat.ask", Prompt: "Trag am 1. Dezember um 10 Uhr Zahnarzt ein"})
	workOne(t, ts.server)
	first := model.requests[0]
	if !first.offers("calendar_create") || !first.offers("web_search") || !first.offers("calendar_search") {
		t.Fatalf("tools missing: %+v", first.Tools)
	}
	if !strings.Contains(first.Messages[0].Content, "Werkzeuge") || !strings.Contains(first.Messages[0].Content, "web_search") {
		t.Fatalf("prompt does not explain the tools: %s", first.Messages[0].Content)
	}
	if res := model.last().toolResult("calendar_create"); !strings.Contains(res, "proposed") || !strings.Contains(res, "Zahnarzt") {
		t.Fatalf("model did not learn the proposal: %s", res)
	}
	answer := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if answer.Status != "done" || answer.Result == nil || !strings.Contains(answer.Result.Text, "vorbereitet") {
		t.Fatalf("answer: %+v", answer)
	}
	child := personalChild(t, ts, j.ID)
	if child.Request.Tool != "calendar.create" || child.Request.ChatID != answer.Request.ChatID {
		t.Fatalf("proposal: %+v", child)
	}
	objects := func() []pimstore.ObjectInfo {
		list, err := pim.Objects(pimstore.Calendar, "alex", "privat")
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "waiting" || child.Phase != "approval" || child.Preview == nil || !strings.Contains(child.Preview.Text, "Zahnarzt") || len(objects()) != 0 {
		t.Fatalf("no approval before writing: %+v, %d objects", child, len(objects()))
	}
	guest, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	other := ts.newClient()
	ts.do(other, "POST", "/api/v1/login", credentials{Name: guest.Name, Password: testPassword})
	if res, _ := ts.do(other, "POST", personalBase+"/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token}); res.StatusCode != 404 {
		t.Fatal("another account approved", res.StatusCode)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	list := objects()
	if child.Status != "done" || len(list) != 1 {
		t.Fatalf("event not written: %+v, %d objects", child, len(list))
	}
	obj, err := pim.Get(pimstore.Calendar, "alex", "privat", list[0].Name)
	if err != nil || !strings.Contains(string(obj.Data), "SUMMARY:Zahnarzt") || !strings.Contains(string(obj.Data), "T100000") || !strings.Contains(string(obj.Data), "T104500") {
		t.Fatalf("event content: %v %s", err, obj.Data)
	}
	// The next question knows what became of the proposal.
	model.add(personalTextReply("Steht drin."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "event-2", Tool: "chat.ask", ChatID: answer.Request.ChatID, Prompt: "Ist der Termin drin?"})
	workOne(t, ts.server)
	if user := model.last().Messages[1].Content; !strings.Contains(user, "Agent-Vorschlag calendar.create") || !strings.Contains(user, "done") {
		t.Fatalf("history lacks the proposal: %s", user)
	}
}

// Rights decide what the model gets: "never" hides the tool, a call of a
// hidden tool is refused with the reason, a change by another account's
// capability does not exist for this account.
func TestPersonalAgentRightsDecideTheTools(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"calendar.create": "never", "web.search": "never"}})
	model.add(personalCallReply("calendar_create", `{"title":"X","start":"2026-12-01T10:00"}`), personalTextReply("Darf ich nicht."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "rights-1", Tool: "chat.ask", Prompt: "Trag X ein"})
	workOne(t, ts.server)
	got := model.last()
	if got.offers("calendar_create") || got.offers("web_search") || !got.offers("calendar_search") || !got.offers("web_read") {
		t.Fatal("rights not applied to the offered tools")
	}
	if res := got.toolResult("calendar_create"); !strings.Contains(res, "not allowed") || !strings.Contains(res, "Rechte") {
		t.Fatalf("refusal without reason: %s", res)
	}
	for _, job := range personalJobsOf(t, ts, ts.client) {
		if job.Parent == j.ID {
			t.Fatal("a forbidden change was proposed")
		}
	}
	if !strings.Contains(model.requests[0].Messages[0].Content, "Gesperrt") {
		t.Fatal("the prompt does not name what is switched off")
	}
	// A user without administration gets no tools of the NAS beyond the
	// own files and the name of the NAS.
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	for _, mt := range ts.server.personalModelTools(bea) {
		if strings.HasPrefix(mt.Cap, "nas.") && !personalAdminFree[mt.Cap] {
			t.Fatalf("user got %s (%s)", mt.Name, mt.Cap)
		}
	}
}

// Reading the own calendar runs inside the answer; after that the internet
// waits for the person (nothing of the NAS reaches a search unseen), and
// the search, once approved, continues the answer with its result.
func TestPersonalAgentInternetAfterPrivateDataAsks(t *testing.T) {
	ts, pim := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	if _, err := pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("Geheimtermin"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	var queries []string
	ts.server.agentSearx = func(_ context.Context, _ string, q string) ([]agent.SearchResult, error) {
		queries = append(queries, q)
		return []agent.SearchResult{{Title: "Wetter", URL: "https://wetter.example/", Snippet: "sonnig"}}, nil
	}
	ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
	model.add(personalCallReply("calendar_search", `{"from":"2026-11-10","to":"2026-11-11"}`),
		personalCallReply("web_search", `{"query":"Geheimtermin Wetter"}`))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "taint-1", Tool: "chat.ask", Prompt: "Was steht am 10.11. an und wie wird das Wetter?"})
	workOne(t, ts.server)
	if res := model.last().toolResult("calendar_search"); !strings.Contains(res, "Geheimtermin") {
		t.Fatalf("calendar not read inline: %s", res)
	}
	if len(queries) != 0 {
		t.Fatal("searched the web after reading the calendar without approval", queries)
	}
	answer := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if answer.Result == nil || !strings.Contains(answer.Result.Text, "Freigabe") {
		t.Fatalf("answer does not ask: %+v", answer.Result)
	}
	child := personalChild(t, ts, j.ID)
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "waiting" || child.Phase != "permission" || child.Preview == nil || !strings.Contains(child.Preview.Text, "Geheimtermin Wetter") {
		t.Fatalf("the card does not show the query: %+v", child.Preview)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	if len(queries) != 1 {
		t.Fatal("approved search did not run", queries)
	}
	model.add(personalTextReply("Es wird sonnig."))
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "done" || child.Result == nil || child.Result.Text != "Es wird sonnig." {
		t.Fatalf("continuation: %+v", child)
	}
	if user := model.last().Messages[1].Content; !strings.Contains(user, "sonnig") {
		t.Fatalf("result of the search did not reach the model: %s", user)
	}
}

// The owner's weather question in a fresh chat: search and page run at
// once; a page whose address the model made up after reading the web asks.
func TestPersonalAgentWeatherFromTheWeb(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	model := personalModelServer(t, ts)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, "<html><head><title>Wetter Berlin</title></head><body><p>Morgen 7 Grad und Regen.</p></body></html>")
	}))
	defer page.Close()
	ts.server.agentWebFactory = func() *agent.Web {
		w := agent.NewWeb()
		w.Check = func(a netip.Addr) bool { return a.IsLoopback() }
		w.Ports = append(w.Ports, page.URL[strings.LastIndex(page.URL, ":")+1:])
		return w
	}
	ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
	ts.server.agentSearx = func(context.Context, string, string) ([]agent.SearchResult, error) {
		return []agent.SearchResult{{Title: "Wetter Berlin", URL: page.URL + "/berlin", Snippet: "Vorhersage"}}, nil
	}
	model.add(personalCallReply("web_search", `{"query":"Wetter Berlin morgen"}`),
		personalCallReply("web_read", `{"url":"`+page.URL+`/berlin"}`),
		personalCallReply("web_read", `{"url":"`+page.URL+`/erfunden"}`))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "weather-1", Tool: "chat.ask", Prompt: "Wie wird das Wetter morgen in Berlin?"})
	workOne(t, ts.server)
	reqs := model.requests
	if len(reqs) < 3 || !strings.Contains(reqs[2].toolResult("web_read"), "7 Grad") {
		t.Fatalf("page of the search result not read: %+v", reqs)
	}
	answer := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	child := personalChild(t, ts, j.ID)
	if !strings.Contains(answer.Result.Text, "Freigabe") || child.Request.Tool != "web.read" {
		t.Fatalf("made-up address did not ask: %+v %+v", answer.Result, child.Request)
	}
}

// Changes of the archived agent's tools: a change that is not approved
// writes nothing, an approved one writes exactly what was shown, and a
// change in between refuses instead of writing something else.
func TestPersonalAgentUpdateDeleteNeedApproval(t *testing.T) {
	ts, pim := personalAgentFixture(t)
	u, _ := ts.users.Get("alex")
	if _, err := pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", pimEvent("Alt"), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	s := ts.server
	run := func(id, tool, args string) pa.Job {
		capID := personalToolCaps[tool]
		req := pa.Request{RequestID: id, Tool: capID, Args: json.RawMessage(`{"tool":"` + tool + `","args":` + args + `}`)}
		j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", req)
		workOne(t, s)
		return personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	}
	// Arguments are checked before anything is prepared.
	if res, _ := ts.request("POST", personalBase+"/jobs", pa.Request{RequestID: "bad", Tool: "calendar.update", Args: json.RawMessage(`{"tool":"web_search","args":{}}`)}); res.StatusCode != 403 {
		t.Fatal("tool of another capability accepted", res.StatusCode)
	}
	bad := run("bad-args", "calendar_update", `{"id":"cal:privat/a.ics","colour":"red"}`)
	if bad.Status != "waiting" || bad.Phase != "permission" {
		t.Fatalf("a direct job asks first: %+v", bad)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+bad.ID+"/approve", map[string]string{"token": bad.Token})
	workOne(t, s)
	if bad = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+bad.ID, nil); bad.Status != "failed" || bad.Error != "tool_failed" {
		t.Fatalf("unknown argument not refused: %+v", bad)
	}
	j := run("upd", "calendar_update", `{"id":"cal:privat/a.ics","title":"Neu"}`)
	if j.Status == "waiting" && j.Phase == "permission" {
		personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+j.ID+"/approve", map[string]string{"token": j.Token})
		workOne(t, s)
		j = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	}
	if j.Phase != "approval" || !strings.Contains(j.Preview.Text, "Neu") {
		t.Fatalf("update without approval card: %+v", j)
	}
	if obj, _ := pim.Get(pimstore.Calendar, "alex", "privat", "a.ics"); !strings.Contains(string(obj.Data), "SUMMARY:Alt") {
		t.Fatal("written before approval")
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+j.ID+"/approve", map[string]string{"token": j.Token})
	workOne(t, s)
	j = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if obj, _ := pim.Get(pimstore.Calendar, "alex", "privat", "a.ics"); j.Status != "done" || !strings.Contains(string(obj.Data), "SUMMARY:Neu") {
		t.Fatalf("approved update not written: %+v", j)
	}
	// Delete is sensitive: even at auto it waits for the card.
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"calendar.delete": "auto"}})
	d := run("del", "calendar_delete", `{"id":"cal:privat/a.ics"}`)
	if d.Status != "waiting" || d.Phase != "approval" {
		t.Fatalf("delete ran without approval: %+v", d)
	}
	// Changed in between: the approval no longer fits.
	if _, err := pim.Put(pimstore.Calendar, "alex", "privat", "a.ics", []byte(strings.Replace(string(pimEvent("Alt")), "SUMMARY:Alt", "SUMMARY:Anders", 1)), pimstore.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+d.ID+"/approve", map[string]string{"token": d.Token})
	workOne(t, s)
	d = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+d.ID, nil)
	if _, err := pim.Get(pimstore.Calendar, "alex", "privat", "a.ics"); err != nil || d.Status == "done" {
		t.Fatalf("deleted what was not approved: %+v %v", d, err)
	}
	// Another account has no such event.
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	if _, err := s.personalPIMBox(bea).openForChange("calendar_update", json.RawMessage(`{"id":"cal:privat/a.ics","title":"x"}`)); err == nil {
		t.Fatal("another account opened the event")
	}
	_ = u
}

// Contacts and reminders through the same path: create maps onto the
// existing capabilities, complete and delete onto the archived tools.
func TestPersonalAgentContactsAndReminders(t *testing.T) {
	ts, pim := personalAgentFixture(t)
	u, _ := ts.users.Get("alex")
	s := ts.server
	into, err := s.personalContactInto(u, json.RawMessage(`{"name":"Anna Müller","phone":"+49 170 1"}`))
	if err != nil {
		t.Fatal(err)
	}
	var fields pimCreateFields
	if json.Unmarshal(into, &fields); fields.Title != "Anna Müller" || fields.Phone != "+49 170 1" || fields.Collection == "" {
		t.Fatalf("contact fields: %s", into)
	}
	if _, err := s.personalContactInto(u, json.RawMessage(`{"name":"x","secret":"y"}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	task, err := s.personalTaskInto(u, json.RawMessage(`{"title":"Müll","due":"2026-12-02"}`))
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(task, &fields); fields.Collection == "" || fields.Due != "2026-12-02" {
		t.Fatalf("task fields: %s", task)
	}
	lists, err := (tasks.Service{Store: pim}).Lists("alex", "de")
	if err != nil || len(lists) == 0 {
		t.Fatal(lists, err)
	}
	mt, ok := s.personalModelTool(u, "tasks_complete")
	if !ok || mt.Cap != "reminders.update" || !mt.Change {
		t.Fatal("tasks_complete missing", mt)
	}
	if _, ok := s.personalModelTool(u, "contacts_search"); !ok {
		t.Fatal("contacts_search missing")
	}
}

// Every tool of the catalog is either given to the Agent with a
// capability and a German description, or left out with a reason.
func TestPersonalAgentCatalogDecided(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	u, _ := ts.users.Get("alex")
	for _, tool := range ts.server.catalogTools(u) {
		capID, reason := personalToolCaps[tool.Name], personalExcluded[tool.Name]
		if capID == "" && reason == "" {
			t.Errorf("catalog tool %s has no decision for the personal Agent", tool.Name)
		}
		if capID != "" {
			if _, ok := personalCapDef(capID); !ok {
				t.Errorf("%s: capability %s missing", tool.Name, capID)
			}
			if personalToolDE[tool.Name] == "" {
				t.Errorf("%s: no German description", tool.Name)
			}
		}
	}
	for name, capID := range personalToolCaps {
		if _, ok := personalCapDef(capID); !ok && !strings.HasSuffix(capID, ".create") {
			t.Errorf("%s: capability %s missing", name, capID)
		}
		if _, ok := ts.server.personal.tools[capID]; !ok {
			t.Errorf("%s: capability %s not registered", name, capID)
		}
	}
	// A destroying call is refused even with approval.
	mt, ok := ts.server.personalModelTool(u, "file_delete")
	if !ok {
		t.Fatal("file_delete missing")
	}
	dir := ts.withShare()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := mt.plan(t.Context(), u, "", json.RawMessage(`{"root":"share/Docs","path":"x.txt","permanent":true,"reason":"test"}`))
	var te *toolcatalog.ToolError
	if !errors.As(err, &te) || !strings.Contains(te.Message, "never") {
		t.Fatal("permanent delete planned", err)
	}
	// Docs has no recycle bin: deleting there is for good as well.
	if _, err := mt.plan(t.Context(), u, "", json.RawMessage(`{"root":"share/Docs","path":"x.txt","reason":"test"}`)); err == nil {
		t.Fatal("delete without a recycle bin planned")
	}
}

// The state of the NAS is read inside the answer; a file action goes
// through the same plan and in-process route as MCP, after approval.
func TestPersonalAgentNASReadAndFileAction(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	dir := ts.withShare()
	// Kyce only reads shares by default (1.91): changing in Docs needs "edit" there.
	personalHTTP[personalSharesView](t, ts, ts.client, "PUT", "/shares", map[string]any{"shares": map[string]string{"share/Docs": shareEdit}})
	model := personalModelServer(t, ts)
	model.add(personalCallReply("system_status", `{}`),
		personalCallReply("folder_create", `{"root":"share/Docs","path":"Steuer","reason":"Ordner für die Steuer"}`),
		personalTextReply("Der NAS läuft. Den Ordner habe ich vorbereitet – bitte freigeben."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "nas-1", Tool: "chat.ask", Prompt: "Wie geht es dem NAS? Leg in Docs einen Ordner Steuer an."})
	workOne(t, ts.server)
	if res := model.requests[1].toolResult("system_status"); res == "" || strings.Contains(res, `"error"`) {
		t.Fatalf("system_status: %s", res)
	}
	child := personalChild(t, ts, j.ID)
	if child.Request.Tool != "nas.files.change" {
		t.Fatalf("proposal: %+v", child.Request)
	}
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if _, err := os.Stat(filepath.Join(dir, "Steuer")); child.Phase != "approval" || err == nil {
		t.Fatalf("folder before approval: %+v %v", child, err)
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if info, err := os.Stat(filepath.Join(dir, "Steuer")); child.Status != "done" || err != nil || !info.IsDir() {
		t.Fatalf("folder not created: %+v %v", child, err)
	}
	// Another account: no state of the NAS, and no folder in a share it
	// may not open.
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	if _, ok := ts.server.personalModelTool(bea, "system_status"); ok {
		t.Fatal("user got the state of the NAS")
	}
	mt, ok := ts.server.personalModelTool(bea, "folder_create")
	if !ok {
		t.Fatal("folder_create missing for users")
	}
	if _, err := mt.plan(t.Context(), bea, "", json.RawMessage(`{"root":"share/Docs","path":"X","reason":"x"}`)); err == nil {
		t.Fatal("user planned a folder in a share it may not open")
	}
}

// The address of the own SearXNG: only administrators set it, only an
// http(s) address without login, query or fragment is taken, and an
// address of the archived KI-Agent keeps working until one is saved.
func TestPersonalAgentWebSettings(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	if err := ts.store.WriteJSON(agentSettingsFile, map[string]any{"search": map[string]string{"url": "http://192.168.1.5:8580"}}); err != nil {
		t.Fatal(err)
	}
	ts.server.agentConf.loaded = false
	if got := personalHTTP[personalWebSettings](t, ts, ts.client, "GET", "/web", nil); got.Searx != "http://192.168.1.5:8580" {
		t.Fatalf("legacy address lost: %+v", got)
	}
	for _, bad := range []string{"ftp://x", "http://user:pw@x", "http://x/?q=1", "x"} {
		if res, _ := ts.do(ts.client, "PUT", personalBase+"/web", map[string]string{"searx": bad}); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, res.StatusCode)
		}
	}
	if got := personalHTTP[personalWebSettings](t, ts, ts.client, "PUT", "/web", map[string]string{"searx": "http://10.0.0.2:8580/"}); got.Searx != "http://10.0.0.2:8580" {
		t.Fatalf("saved: %+v", got)
	}
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	other := ts.newClient()
	ts.do(other, "POST", "/api/v1/login", credentials{Name: bea.Name, Password: testPassword})
	if res, _ := ts.do(other, "PUT", personalBase+"/web", map[string]string{"searx": ""}); res.StatusCode != http.StatusForbidden {
		t.Fatal("a user changed the search", res.StatusCode)
	}
	if ts.server.personalWeb().Searx != "http://10.0.0.2:8580" {
		t.Fatal("setting changed by a user")
	}
}

// Mail through the archived agent's tools: reading runs in the answer,
// sending waits for the card and then goes out exactly once.
func TestPersonalAgentMailSearchAndSend(t *testing.T) {
	ts, provider, _ := newMailServer(t)
	ts.server.opts.PersonalDataDir = t.TempDir()
	ts.server.initPersonalTools()
	ts.grantMail("alex")
	ts.addMailbox(ts.client, provider)
	provider.Deliver("INBOX", fixtureDelivery)
	model := personalModelServer(t, ts)
	model.add(personalCallReply("mail_search", `{"query":"Liefertermin"}`),
		personalCallReply("mail_send", `{"to":["vendor@example.test"],"subject":"Re: Liefertermin","text":"Der 30. November passt."}`),
		personalTextReply("Die Antwort ist vorbereitet – bitte freigeben."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "mail-1", Tool: "chat.ask", Prompt: "Such die Mail zum Liefertermin und antworte, dass es passt"})
	workOne(t, ts.server)
	u, _ := ts.users.Get("alex")
	personalExamples(t, ts.server.personalModelTools(u))
	// 1.91: Kyce on the phone reads the newest mails through /kyce/source (mail_list).
	if lt, ok := ts.server.personalModelTool(u, "mail_list"); !ok || lt.Change || lt.read == nil {
		t.Fatal("mail_list is no read tool for the phone")
	}
	if res := model.last().toolResult("mail_search"); !strings.Contains(res, "Liefertermin") {
		t.Fatalf("mail not searched: %s", res)
	}
	child := personalChild(t, ts, j.ID)
	if child.Request.Tool != "mail.new" {
		t.Fatalf("proposal: %+v", child.Request)
	}
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Phase != "approval" || len(provider.Sent()) != 0 || !strings.Contains(child.Preview.Text, "vendor@example.test") {
		t.Fatalf("sent without approval: %+v %d", child, len(provider.Sent()))
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "done" || len(provider.Sent()) != 1 {
		t.Fatalf("approved mail not sent once: %+v %d", child, len(provider.Sent()))
	}
	// Without the release of Mail the account has no mail tools.
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	if _, ok := ts.server.personalModelTool(bea, "mail_search"); ok {
		t.Fatal("an account without Mail got mail tools")
	}
}

// personalExamples checks that the example of every German description is
// a valid call of its tool: the model copies these.
func personalExamples(t *testing.T, tools []*personalModelTool) {
	t.Helper()
	for _, mt := range tools {
		_, example, ok := strings.Cut(mt.Description, "Beispiel: ")
		if !ok {
			continue
		}
		if err := toolcatalog.ValidateArguments(mt.Params, json.RawMessage(strings.TrimSpace(example))); err != nil {
			t.Errorf("%s: example %s does not fit: %v", mt.Name, example, err)
		}
	}
}

// One table over every capability of model tools: rights hide its tools,
// changes ask, a user without administration has none of the NAS, and
// arguments of another capability or unknown fields are refused.
func TestPersonalAgentEveryCapability(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	ts.withShare()
	fakeHA := &fakeHAServer{}
	ha := fakeHA.start(t)
	if res, body := ts.request("PUT", "/api/v1/homeassistant/settings", map[string]any{"enabled": true, "url": ha.URL, "token": "ha-token", "domains": []string{"light"}}); res.StatusCode != 200 {
		t.Fatalf("ha: %d %s", res.StatusCode, body)
	}
	s := ts.server
	u, _ := ts.users.Get("alex")
	bea, _ := ts.users.Create("bea", testPassword, auth.RoleUser)
	all := s.personalModelTools(u)
	personalExamples(t, all)
	byCap := map[string][]*personalModelTool{}
	for _, mt := range all {
		byCap[mt.Cap] = append(byCap[mt.Cap], mt)
	}
	never := map[string]pa.Level{"calendar.create": pa.Never, "contacts.create": pa.Never, "reminders.create": pa.Never,
		personalScheduleRemind: pa.Never, personalScheduleAgent: pa.Never, personalScheduleList: pa.Never,
		personalScheduleUpdate: pa.Never, personalScheduleDelete: pa.Never, personalScheduleRun: pa.Never}
	for _, c := range personalAgentCaps {
		never[c.ID] = pa.Never
	}
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": never})
	caps := map[string]pa.Capability{}
	if err := s.personalTxn(u, false, func(a *personalAccount) error {
		for _, c := range s.personalCaps(u, a) {
			caps[c.ID] = c
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if offered := s.personalOffered(u, caps); len(offered) != 0 {
		t.Fatalf("tools offered at never: %d", len(offered))
	}
	for _, c := range personalAgentCaps {
		t.Run(c.ID, func(t *testing.T) {
			tool := s.personal.tools[c.ID]
			if c.ID == "web.free" || c.ID == "change.free" {
				if tool.Prepare != nil || tool.Preferred != pa.Ask {
					t.Fatal("web.free and change.free must be a right only, asking by default")
				}
				return
			}
			// Approval: every change asks at most, deletes and the NAS
			// always; the engine re-checks before writing.
			if c.Change && (c.Ceiling != pa.Ask || tool.Apply == nil || tool.MustApprove == nil || tool.EffectKey == nil) {
				t.Fatal("a change without the approval path")
			}
			sensitive := strings.HasSuffix(c.ID, ".delete") || c.ID == "mail.new" || c.ID == "mail.organize" || strings.HasPrefix(c.ID, "nas.") && c.Change && c.ID != "nas.home.change" &&
				c.ID != personalMonitorChange // 1.83 (AP G): own_change, asks ab Werk, no data loss
			if c.Change && sensitive != c.Sensitive {
				t.Fatalf("sensitive %v, want %v", c.Sensitive, sensitive)
			}
			// Another account without administration.
			if strings.HasPrefix(c.ID, "nas.") && !personalAdminFree[c.ID] && tool.Available(bea) == nil {
				t.Fatal("available to a user")
			}
			tools := byCap[c.ID]
			if len(tools) == 0 {
				if c.ID != "mail.search" && c.ID != "mail.draft" && c.ID != "mail.new" && c.ID != "mail.organize" {
					t.Fatal("no tool in the fixture")
				}
				return
			}
			mt := tools[0]
			// Rights: a call at never is refused with the capability's name.
			st := &personalTurnState{keys: map[string]bool{}, results: map[string]string{}}
			text, _ := s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: "x"}, caps, s.personalOffered(u, caps), st, mt.Name, json.RawMessage(`{}`))
			if !strings.Contains(text, "not allowed") || len(st.proposals) != 0 {
				t.Fatalf("call at never: %s", text)
			}
			// Arguments: an unknown field, or a tool of another capability.
			r := pa.Request{Tool: c.ID, RequestID: "args", Args: json.RawMessage(`{"tool":"` + mt.Name + `","args":{"zzz":1}}`)}
			if mt.into == nil {
				if _, err := tool.Prepare(t.Context(), u, r); err == nil {
					t.Fatal("unknown argument prepared")
				}
			}
			other := "web_search"
			if c.ID == "web.search" {
				other = "web_read"
			}
			r.Args = json.RawMessage(`{"tool":"` + other + `","args":{}}`)
			if tool.Check != nil && mt.into == nil && tool.Check(t.Context(), u, r) == nil {
				t.Fatal("tool of another capability accepted")
			}
		})
	}
	// 1.83 (AP H): the new tools follow the same rules. schedule_from_template
	// belongs to schedule.create (never above: not offered, refused);
	// memory_save after foreign content asks through memory.foreign and is
	// refused at never; task_note_set exists only in a run of a task.
	st := &personalTurnState{keys: map[string]bool{}, results: map[string]string{}}
	if text, _ := s.personalAgentCall(t.Context(), u, pa.Request{RequestID: "x", Prompt: "x"}, caps, s.personalOffered(u, caps), st, "schedule_from_template", json.RawMessage(`{"template":"weekly-overview"}`)); !strings.Contains(text, "not allowed") || len(st.proposals) != 0 {
		t.Fatalf("schedule_from_template at never: %s", text)
	}
	personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{personalMemoryForeignCap: "never"}})
	st.foreign, st.textForeign = "private", true
	if text := s.personalRememberForeign(t.Context(), u, pa.Request{RequestID: "x", Prompt: "x"}, st, json.RawMessage(`{"text":"Anna wohnt in Mainz"}`)); !strings.Contains(text, "not allowed") || len(st.proposals) != 0 {
		t.Fatalf("memory from foreign content at never: %s", text)
	}
	if text := s.personalTaskNoteSet(u, st, json.RawMessage(`{"text":"x"}`)); !strings.Contains(text, "only in a run") {
		t.Fatalf("task_note_set outside a run: %s", text)
	}
	mt := s.personalTemplateModel(u)
	if mt.Cap != personalScheduleAgent || !mt.Change || toolcatalog.ValidateArguments(mt.Params, json.RawMessage(`{"template":"x","zzz":1}`)) == nil {
		t.Fatalf("schedule_from_template: %+v", mt)
	}
}

// Home Assistant: devices released for MCP are read in the answer, an
// unreleased one is not visible, switching waits for the card and then
// calls Home Assistant exactly once.
func TestPersonalAgentHomeAssistant(t *testing.T) {
	ts, _ := personalAgentFixture(t)
	fakeHA := &fakeHAServer{}
	ha := fakeHA.start(t)
	if res, body := ts.request("PUT", "/api/v1/homeassistant/settings", map[string]any{"enabled": true, "url": ha.URL, "token": "ha-token", "domains": []string{"light"}}); res.StatusCode != 200 {
		t.Fatalf("ha: %d %s", res.StatusCode, body)
	}
	model := personalModelServer(t, ts)
	model.add(personalCallReply("ha_entities", `{}`),
		personalCallReply("ha_call", `{"domain":"light","service":"turn_on","entities":["light.kitchen"],"reason":"Gewünscht"}`),
		personalTextReply("Licht ist vorbereitet – bitte freigeben."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "ha-1", Tool: "chat.ask", Prompt: "Mach das Licht in der Küche an"})
	workOne(t, ts.server)
	if res := model.requests[1].toolResult("ha_entities"); !strings.Contains(res, "light.kitchen") || strings.Contains(res, "switch.pump") {
		t.Fatalf("entities: %s", res)
	}
	child := personalChild(t, ts, j.ID)
	if child.Request.Tool != "nas.home.change" {
		t.Fatalf("proposal: %+v", child.Request)
	}
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	calls := func() int { fakeHA.mu.Lock(); defer fakeHA.mu.Unlock(); return len(fakeHA.calls) }
	if child.Phase != "approval" || calls() != 0 {
		t.Fatalf("switched without approval: %+v %d", child, calls())
	}
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs/"+child.ID+"/approve", map[string]string{"token": child.Token})
	workOne(t, ts.server)
	child = personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+child.ID, nil)
	if child.Status != "done" || calls() != 1 {
		t.Fatalf("approved switch: %+v %d", child, calls())
	}
	u, _ := ts.users.Get("alex")
	mt, _ := ts.server.personalModelTool(u, "ha_call")
	if _, err := mt.plan(t.Context(), u, "", json.RawMessage(`{"domain":"switch","service":"turn_off","entities":["switch.pump"],"reason":"x"}`)); err == nil {
		t.Fatal("unreleased device planned")
	}
}

// "Internet auch nach gelesenen Daten": auto searches after the calendar
// without the card, never refuses.
func TestPersonalAgentWebFreeRight(t *testing.T) {
	for _, level := range []string{"auto", "never"} {
		t.Run(level, func(t *testing.T) {
			ts, _ := personalAgentFixture(t)
			model := personalModelServer(t, ts)
			searched := 0
			ts.server.personal.web = &personalWebSettings{Searx: "http://searx.test"}
			ts.server.agentSearx = func(context.Context, string, string) ([]agent.SearchResult, error) {
				searched++
				return []agent.SearchResult{{Title: "Wetter", URL: "https://wetter.example/", Snippet: "sonnig"}}, nil
			}
			personalHTTP[pa.State](t, ts, ts.client, "PUT", "/settings", map[string]any{"rights": map[string]string{"web.free": level}})
			model.add(personalCallReply("calendar_search", `{}`), personalCallReply("web_search", `{"query":"Wetter"}`), personalTextReply("ok"))
			j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "free-" + level, Tool: "chat.ask", Prompt: "Termine und Wetter"})
			workOne(t, ts.server)
			res := model.last().toolResult("web_search")
			for _, job := range personalJobsOf(t, ts, ts.client) {
				if job.Parent == j.ID {
					t.Fatal("asked although the right decides", level)
				}
			}
			if level == "auto" && (searched != 1 || !strings.Contains(res, "sonnig")) || level == "never" && (searched != 0 || !strings.Contains(res, "switched off")) {
				t.Fatalf("%s: searched %d, %s", level, searched, res)
			}
		})
	}
}
