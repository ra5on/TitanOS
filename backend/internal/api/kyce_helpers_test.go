package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
)

func helperModes(t *testing.T, ts *testServer, from string) (map[string]kyceHelperView, map[string]any) {
	t.Helper()
	code, body := ts.kyceReq("GET", "/api/v1/kyce/helpers?from="+from, nil)
	if code != 200 {
		t.Fatalf("helpers: %d %s", code, body)
	}
	var v struct {
		Blocked string           `json:"blocked"`
		Read    bool             `json:"read"`
		Helpers []kyceHelperView `json:"helpers"`
	}
	_ = json.Unmarshal(body, &v)
	out := map[string]kyceHelperView{}
	for _, h := range v.Helpers {
		out[h.ID] = h
	}
	return out, map[string]any{"blocked": v.Blocked, "read": v.Read}
}

// The tasks of the Kyce fields follow the rights: ab Werk reading only, so
// a change shows its result in the answer; with "Lesen und ändern" it is
// done, with "Nachfragen" after the card; reading at never hides them.
func TestKyceHelpersFollowRights(t *testing.T) {
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	got, state := helperModes(t, ts, "notes")
	if state["blocked"] != "" || state["read"] != true {
		t.Fatalf("state: %v", state)
	}
	if got["notes.summary"].Mode != "read" || got["notes.checklist"].Mode != "answer" {
		t.Fatalf("defaults: %+v", got)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"areas": map[string]string{"notes": "write", "contacts": "never"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	if got, _ = helperModes(t, ts, "notes"); got["notes.checklist"].Mode != "do" || got["notes.checklist"].Asks {
		t.Fatalf("write auto: %+v", got["notes.checklist"])
	}
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"notes:write": "ask"}}); c != 200 {
		t.Fatalf("mine: %d %s", c, b)
	}
	if got, _ = helperModes(t, ts, "notes"); got["notes.checklist"].Mode != "do" || !got["notes.checklist"].Asks {
		t.Fatalf("write ask: %+v", got["notes.checklist"])
	}
	// Contacts at never: no tasks, and a start is refused; the mail task
	// that would write a contact only shows the result.
	if got, state = helperModes(t, ts, "contacts"); len(got) != 0 || state["read"] != false {
		t.Fatalf("never: %+v %v", got, state)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/helpers/contacts.duplicates", map[string]any{}); c != 403 || errorCode(t, b) != "kyce_denied" {
		t.Fatalf("refused: %d %s", c, b)
	}
	if got, _ = helperModes(t, ts, "mail"); got["mail.contact"].Mode != "answer" || got["mail.reply"].Block != "antwort" {
		t.Fatalf("mail: %+v", got)
	}
	if c, _ := ts.kyceReq("GET", "/api/v1/kyce/helpers?from=files", nil); c != 400 {
		t.Fatal("unknown program")
	}
	// Stopped by the person: the field says why.
	if c, _ := ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]any{"stopped": true}); c != 200 {
		t.Fatal("stop")
	}
	if _, state = helperModes(t, ts, "mail"); state["blocked"] != "stopped" {
		t.Fatalf("blocked: %v", state)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.summary", map[string]any{"items": []any{map[string]any{"kind": "mail", "id": "a/INBOX/1"}}}); c != 409 || errorCode(t, b) != "kyce_stopped" {
		t.Fatalf("stopped run: %d %s", c, b)
	}
}

// A task runs as a chat of the account: its prompt names the mail by its
// reference (not by the subject), the chat is titled after it, and a
// second task goes into the same chat.
func TestKyceHelperRun(t *testing.T) {
	m := &fakeKyceModel{replies: []agent.Message{{Role: "assistant", Content: "Kurz: Rechnung."}, {Role: "assistant", Content: "```antwort\nDanke!\n```"}}}
	ts, _ := kyceTestServer(t, m)
	item := map[string]any{"kind": "mail", "id": "a/INBOX/42", "label": "Rechnung März", "ref": map[string]string{"account": "a", "folder": "INBOX", "uid": "42"}}
	c, b := ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.summary", map[string]any{"items": []any{item}})
	if c != 202 {
		t.Fatalf("start: %d %s", c, b)
	}
	var started kyceStarted
	_ = json.Unmarshal(b, &started)
	v := ts.kyceWaitRun(started.Chat)
	if v.Title != "Mail · Zusammenfassen: Rechnung März" || v.Kind != kyce.KindChat {
		t.Fatalf("chat: %q %q", v.Title, v.Kind)
	}
	q := v.Messages[0].Content
	if strings.Contains(q, "Rechnung März") || !strings.Contains(q, `"uid":"42"`) {
		t.Fatalf("prompt: %s", q)
	}
	c, b = ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.reply", map[string]any{"items": []any{item}, "text": "kurz und förmlich", "chat": started.Chat})
	if c != 202 {
		t.Fatalf("second: %d %s", c, b)
	}
	v = ts.kyceWaitRun(started.Chat)
	if len(v.Messages) != 4 || !strings.Contains(v.Messages[2].Content, `"kurz und förmlich"`) || !strings.Contains(v.Messages[3].Content, "Danke!") {
		t.Fatalf("same chat: %+v", v.Messages)
	}
	// Bad input in German, an unknown task, a missing chat.
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.summary", map[string]any{"items": []any{}}); c != 400 || errorCode(t, b) != "kyce_invalid" {
		t.Fatalf("nothing chosen: %d %s", c, b)
	}
	if c, _ := ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.nope", map[string]any{}); c != 404 {
		t.Fatal("unknown")
	}
	if c, _ := ts.kyceReq("POST", "/api/v1/kyce/helpers/mail.ask", map[string]any{"text": "Hallo", "chat": "0123456789abcdef"}); c != 404 {
		t.Fatal("missing chat")
	}
}

// Presets make ordinary schedules, count towards the limit and follow the
// areas; the NAS watcher is for administrators only.
func TestKycePresets(t *testing.T) {
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	s := ts.server
	code, body := ts.kyceReq("GET", "/api/v1/kyce/presets", nil)
	if code != 200 {
		t.Fatalf("presets: %d %s", code, body)
	}
	var list struct {
		Presets []kycePresetView `json:"presets"`
	}
	_ = json.Unmarshal(body, &list)
	byID := map[string]kycePresetView{}
	for _, p := range list.Presets {
		byID[p.ID] = p
	}
	if !byID["outlook-day"].Available || byID["watch-nas"].Available || byID["watch-nas"].Missing != "nas.view" {
		t.Fatalf("owner defaults: %+v", byID)
	}
	if strings.Contains(string(body), "calendar_list") {
		t.Fatal("the prompts stay on the server")
	}
	c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/watch-sender", map[string]any{"params": map[string]string{"sender": "anna@example.org"}, "when": "every 30m"})
	if c != 201 {
		t.Fatalf("create: %d %s", c, b)
	}
	var x kyceScheduleView
	_ = json.Unmarshal(b, &x)
	if x.Title != "Mail von anna@example.org" || x.When != "every 30m" || !strings.Contains(x.Prompt, kyce.SinceMark) {
		t.Fatalf("schedule: %+v", x)
	}
	// 1.95: the schedules list shows its rhythm from form.
	if x.Form.Repeat != "every" || x.Form.Every != 30 || x.Form.Unit != "m" || x.Project != "" {
		t.Fatalf("form: %+v", x.Form)
	}
	// A preset can belong to a project (it then runs in a chat of it); an
	// unknown project is refused.
	c, b = ts.kyceReq("POST", "/api/v1/kyce/projects", map[string]any{"name": "Umzug"})
	var proj kyceProjectView
	_ = json.Unmarshal(b, &proj)
	if c != 201 {
		t.Fatalf("project: %d %s", c, b)
	}
	c, b = ts.kyceReq("POST", "/api/v1/kyce/presets/review-week", map[string]any{"project": proj.ID})
	var y kyceScheduleView
	_ = json.Unmarshal(b, &y)
	if c != 201 || y.Project != proj.ID || y.ProjectName != "Umzug" || y.Form.Repeat != "weekly" || y.Form.Time != "18:00" {
		t.Fatalf("with project: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/review-week", map[string]any{"project": "gibtsnicht"}); c != 404 || errorCode(t, b) != "kyce_not_found" {
		t.Fatalf("unknown project: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/watch-sender", map[string]any{}); c != 400 || errorCode(t, b) != "kyce_invalid" {
		t.Fatalf("sender missing: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/watch-nas", map[string]any{}); c != 403 || errorCode(t, b) != "kyce_denied" {
		t.Fatalf("nas.view never: %d %s", c, b)
	}
	// The limit of all schedules.
	for i := 2; i < kyce.ScheduleMax; i++ {
		if c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/review-week", map[string]any{}); c != 201 {
			t.Fatalf("%d: %d %s", i, c, b)
		}
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/review-week", map[string]any{}); c != 400 || !strings.Contains(string(b), "Höchstens") {
		t.Fatalf("limit: %d %s", c, b)
	}
	// A person with the role user does not see the NAS watcher at all.
	bea, err := s.opts.Users.Create("bea", testPassword, auth.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range s.kycePresetsFor(bea) {
		if p.ID == "watch-nas" {
			t.Fatal("user sees the NAS watcher")
		}
	}
	if len(s.kyceHelpersFor(bea, "mail")) == 0 {
		t.Fatal("a user has the mail tasks too")
	}
}

// The watcher's run fills in the mark of the last run when it runs (the
// quiet answer itself: kyce.TestQuietAndSince).
func TestKyceQuietScheduledRun(t *testing.T) {
	m := &fakeKyceModel{replies: []agent.Message{{Role: "assistant", Content: kyce.QuietAnswer}}}
	ts, _ := kyceTestServer(t, m)
	c, b := ts.kyceReq("POST", "/api/v1/kyce/presets/watch-sender", map[string]any{"params": map[string]string{"sender": "anna@example.org"}})
	if c != 201 {
		t.Fatalf("create: %d %s", c, b)
	}
	var x kyceScheduleView
	_ = json.Unmarshal(b, &x)
	c, b = ts.kyceReq("POST", "/api/v1/kyce/schedules/"+x.ID+"/run", nil)
	if c != 202 {
		t.Fatalf("run: %d %s", c, b)
	}
	var started struct{ Chat string }
	_ = json.Unmarshal(b, &started)
	v := ts.kyceWaitRun(started.Chat)
	if strings.Contains(v.Messages[0].Content, kyce.SinceMark) || !strings.Contains(v.Messages[0].Content, "seit 20") {
		t.Fatalf("since: %s", v.Messages[0].Content)
	}
}
