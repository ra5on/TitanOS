package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

func decodeKyce[T any](t *testing.T, code int, body []byte, want int) T {
	t.Helper()
	var v T
	if code != want || json.Unmarshal(body, &v) != nil {
		t.Fatalf("%d (want %d): %s", code, want, body)
	}
	return v
}

// Projects over the routes of the page: create, the checklist point by
// point, files of the NAS as references, schedules of the project, and
// deleting it with its schedules.
func TestKyceProjectRoutes(t *testing.T) {
	m := &fakeKyceModel{}
	ts, _ := kyceTestServer(t, m)
	dir := ts.withShare()
	if err := os.WriteFile(filepath.Join(dir, "plan.pdf"), []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "Ordner"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, body := ts.kyceReq("POST", "/api/v1/kyce/projects", map[string]any{"name": "", "notes": "x"})
	if code != 400 || !strings.Contains(string(body), "Name mit 1 bis 60 Zeichen") {
		t.Fatalf("empty name: %d %s", code, body)
	}
	code, body = ts.kyceReq("POST", "/api/v1/kyce/projects", map[string]any{"name": "Auto-Restauration", "notes": "Golf II", "color": "#34c759", "items": []map[string]any{{"text": "Bremsen"}, {"text": "Lack"}}})
	p := decodeKyce[kyceProjectView](t, code, body, 201)
	if p.Open != 2 || len(p.Items) != 2 || p.Color != "#34c759" {
		t.Fatalf("%+v", p)
	}
	base := "/api/v1/kyce/projects/" + p.ID
	code, body = ts.kyceReq("POST", base+"/items", map[string]string{"text": "TÜV"})
	p = decodeKyce[kyceProjectView](t, code, body, 200)
	code, body = ts.kyceReq("PATCH", base+"/items/"+p.Items[0].ID, map[string]bool{"done": true})
	p = decodeKyce[kyceProjectView](t, code, body, 200)
	if !p.Items[0].Done || p.Open != 2 || len(p.Items) != 3 {
		t.Fatalf("%+v", p)
	}
	code, body = ts.kyceReq("DELETE", base+"/items/"+p.Items[1].ID, nil)
	p = decodeKyce[kyceProjectView](t, code, body, 200)
	if len(p.Items) != 2 || p.Items[1].Text != "TÜV" {
		t.Fatalf("%+v", p.Items)
	}
	if c, _ := ts.kyceReq("PATCH", base+"/items/0123456789abcdef", map[string]bool{"done": true}); c != 404 {
		t.Fatalf("missing item: %d", c)
	}
	code, body = ts.kyceReq("PUT", base, map[string]any{"name": "Golf"})
	if p = decodeKyce[kyceProjectView](t, code, body, 200); p.Name != "Golf" || p.Notes != "Golf II" || len(p.Items) != 2 {
		t.Fatalf("%+v", p)
	}
	// Files: only what the account may read, as references.
	_, rb := ts.kyceReq("GET", "/api/v1/files/roots", nil)
	var roots []struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(rb, &roots); len(roots) == 0 {
		t.Fatalf("roots: %s", rb)
	}
	root := roots[0].ID
	if c, b := ts.kyceReq("POST", base+"/files", map[string]any{"refs": []string{root + ":fehlt.pdf"}}); c != 404 {
		t.Fatalf("missing file: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", base+"/files", map[string]any{"refs": []string{"nichtda:plan.pdf"}}); c != 404 {
		t.Fatalf("foreign root: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", base+"/files", map[string]any{"refs": []string{root + ":Ordner"}}); c != 404 && c != 400 {
		t.Fatalf("folder: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", base+"/files", map[string]any{"refs": []string{root + ":../../etc/passwd"}}); c != 404 {
		t.Fatalf("outside: %d %s", c, b)
	}
	code, body = ts.kyceReq("POST", base+"/files", map[string]any{"refs": []string{root + ":plan.pdf", root + ":plan.pdf"}})
	p = decodeKyce[kyceProjectView](t, code, body, 200)
	if len(p.Files) != 1 || p.Files[0].Name != "plan.pdf" || p.Files[0].Size != 4 {
		t.Fatalf("%+v", p.Files)
	}
	// Schedules of the project: its name in the view, the form of the rhythm.
	code, body = ts.kyceReq("POST", "/api/v1/kyce/schedules", map[string]any{"when": "weekly mo,mi,fr 18:00", "prompt": "Stand", "project": p.ID})
	x := decodeKyce[kyceScheduleView](t, code, body, 201)
	if x.ProjectName != "Golf" || x.Form.Repeat != "weekly" || strings.Join(x.Form.Days, ",") != "mo,mi,fr" || !strings.Contains(x.Line, "Mo, Mi, Fr um 18:00") {
		t.Fatalf("%+v", x)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/schedules", map[string]any{"when": "daily 07:00", "prompt": "Wetter"}); c != 201 {
		t.Fatalf("plain: %d %s", c, b)
	}
	code, body = ts.kyceReq("PUT", "/api/v1/kyce/schedules/"+x.ID, map[string]any{"when": "monatlich letzter 08:00", "prompt": "Stand", "title": "Monat", "project": p.ID})
	if y := decodeKyce[kyceScheduleView](t, code, body, 200); y.Form.Repeat != "monthly" || y.Form.MonthDay != 0 || y.Title != "Monat" {
		t.Fatalf("%+v", y)
	}
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/schedules/"+x.ID, map[string]any{"when": "every 5m", "prompt": "Stand"}); c != 400 || !strings.Contains(string(b), "15 Minuten") {
		t.Fatalf("bad change: %d %s", c, b)
	}
	code, body = ts.kyceReq("GET", "/api/v1/kyce/schedules?project="+p.ID, nil)
	only := decodeKyce[struct{ Schedules []kyceScheduleView }](t, code, body, 200)
	if len(only.Schedules) != 1 {
		t.Fatalf("%+v", only)
	}
	code, body = ts.kyceReq("GET", "/api/v1/kyce/projects", nil)
	list := decodeKyce[struct{ Projects []kyceProjectView }](t, code, body, 200)
	if len(list.Projects) != 1 || list.Projects[0].Schedules != 1 {
		t.Fatalf("%+v", list)
	}
	// A chat of the project.
	code, body = ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]any{"title": "Teile", "project": p.ID})
	if c := decodeKyce[kyce.ChatInfo](t, code, body, 201); c.Project != p.ID {
		t.Fatalf("%+v", c)
	}
	if c, _ := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]any{"title": "x", "project": "0123456789abcdef"}); c != 404 {
		t.Fatalf("chat of a missing project: %d", c)
	}
	// Deleting it deletes its schedule, not the other one; chats stay.
	code, body = ts.kyceReq("DELETE", base, nil)
	if gone := decodeKyce[struct{ Schedules int }](t, code, body, 200); gone.Schedules != 1 {
		t.Fatalf("%+v", gone)
	}
	code, body = ts.kyceReq("GET", "/api/v1/kyce/schedules", nil)
	if all := decodeKyce[struct{ Schedules []kyceScheduleView }](t, code, body, 200); len(all.Schedules) != 1 || all.Schedules[0].Project != "" {
		t.Fatalf("%+v", all)
	}
	code, body = ts.kyceReq("GET", "/api/v1/kyce/chats", nil)
	if chats := decodeKyce[struct{ Chats []kyce.ChatInfo }](t, code, body, 200); len(chats.Chats) != 1 {
		t.Fatalf("%+v", chats)
	}
	if c, _ := ts.kyceReq("GET", base, nil); c != 404 {
		t.Fatalf("still there: %d", c)
	}
	// Changes only from a page of TitanOS itself.
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/kyce/projects", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Origin", "https://evil.example")
	res, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", res.StatusCode)
	}
}

// In a chat of a project the model sees its notes and list, ticks off a
// point and plans a schedule that belongs to the project; a scheduled run
// of the project happens in a new chat of it.
func TestKyceProjectChatTicksOffAndPlans(t *testing.T) {
	m := &fakeKyceModel{native: true}
	ts, _ := kyceTestServer(t, m)
	s := ts.server
	owner, _ := s.opts.Users.Get("alex")
	st := s.kyceStore(owner)
	items := []kyce.ProjectItem{{Text: "Bremsen erneuern"}, {Text: "Lack"}}
	name, notes := "Auto", "Golf II, Baujahr 1988"
	p, err := st.SaveProject("", kyce.ProjectInput{Name: &name, Notes: &notes, Items: &items}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m.replies = []agent.Message{
		nativeToolCall("project", `{"op":"done","item":"Bremsen"}`),
		nativeToolCall("schedule", `{"action":"create","when":"weekly mo 08:00","prompt":"Was ist noch offen?"}`),
		{Role: "assistant", Content: "Abgehakt."},
	}
	code, body := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]any{"text": "Bremsen sind fertig", "project": p.ID})
	started := decodeKyce[kyceStarted](t, code, body, http.StatusAccepted)
	v := ts.kyceWaitRun(started.Chat)
	if v.Project != p.ID || v.Messages[len(v.Messages)-1].Content != "Abgehakt." {
		t.Fatalf("%+v", v.Chat)
	}
	sys := m.requests()[0].Messages[0].Content
	for _, want := range []string{"PROJEKT", "Projekt „Auto“", "Notizen: Golf II", "Offen: Bremsen erneuern; Lack"} {
		if !strings.Contains(sys, want) {
			t.Errorf("system prompt lacks %q", want)
		}
	}
	named := false
	for _, tool := range m.requests()[0].Tools {
		named = named || tool.Function.Name == "project"
	}
	if !named {
		t.Fatal("tool project not offered")
	}
	got, _ := st.Project(p.ID)
	if !got.Items[0].Done || got.Items[0].By != "Kyce" || got.Items[1].Done {
		t.Fatalf("%+v", got.Items)
	}
	list, _ := st.Schedules()
	if len(list) != 1 || list[0].Project != p.ID {
		t.Fatalf("%+v", list)
	}
	// Its run: a new chat of the project, with the project's context.
	m.replies = []agent.Message{{Role: "assistant", Content: "Offen ist noch Lack."}}
	before := len(m.requests())
	fired, err := s.kyceFire(owner, list[0])
	if err != nil {
		t.Fatal(err)
	}
	run := ts.kyceWaitRun(fired.Chat)
	if run.Project != p.ID || run.Kind != kyce.KindScheduled || fired.Chat == started.Chat {
		t.Fatalf("%+v", run.Chat)
	}
	if sys := m.requests()[before].Messages[0].Content; !strings.Contains(sys, "Erledigt: Bremsen erneuern") || !strings.Contains(sys, "GEPLANTER LAUF") {
		t.Fatalf("scheduled prompt: %s", sys)
	}
	// Removing a point is a delete: it asks (area agent, delete: Nachfragen).
	m.replies = []agent.Message{nativeToolCall("project", `{"op":"remove","item":"Lack"}`), {Role: "assistant", Content: "Gut."}}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/messages", map[string]string{"text": "Lack fällt weg"}); c != http.StatusAccepted {
		t.Fatalf("%d %s", c, b)
	}
	a := ts.waitApproval()
	if a.Tool != "project" || !strings.Contains(a.Summary, "„Lack“") {
		t.Fatalf("%+v", a)
	}
	ts.kyceReq("POST", "/api/v1/kyce-app/approvals/"+a.ID, map[string]bool{"approve": false})
	ts.kyceWaitRun(started.Chat)
	if got, _ := st.Project(p.ID); len(got.Items) != 2 {
		t.Fatalf("removed without approval: %+v", got.Items)
	}
	// The project goes: a chat of it can no longer change anything.
	if _, err := st.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	m.replies = []agent.Message{nativeToolCall("project", `{"op":"done","item":"Lack"}`), {Role: "assistant", Content: "Geht nicht."}}
	ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/messages", map[string]string{"text": "Lack ist fertig"})
	v = ts.kyceWaitRun(started.Chat)
	failedStep := false
	for _, msg := range v.Messages {
		if msg.Tool != nil && strings.Contains(msg.Tool.Result, "gibt es nicht mehr") {
			failedStep = true
		}
	}
	if !failedStep {
		t.Fatalf("%+v", v.Messages)
	}
}
