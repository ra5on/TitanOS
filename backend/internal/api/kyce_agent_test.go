package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/kyce"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// fakeKyceModel answers with the replies it was given, one per round; a
// reply "WAIT" blocks until the run is stopped.
type fakeKyceModel struct {
	mu      sync.Mutex
	replies []agent.Message
	seen    []agent.ChatRequest
	native  bool
}

func (f *fakeKyceModel) Chat(ctx context.Context, r agent.ChatRequest, on func(agent.Chunk)) (agent.Message, agent.Stats, error) {
	f.mu.Lock()
	f.seen = append(f.seen, r)
	var m agent.Message
	if len(f.replies) > 0 {
		m, f.replies = f.replies[0], f.replies[1:]
	} else {
		m = agent.Message{Role: "assistant", Content: "fertig"}
	}
	f.mu.Unlock()
	if m.Content == "WAIT" {
		<-ctx.Done()
		return agent.Message{}, agent.Stats{}, ctx.Err()
	}
	if on != nil && m.Content != "" {
		on(agent.Chunk{Content: m.Content})
	}
	return m, agent.Stats{}, nil
}

func (f *fakeKyceModel) Models(context.Context) ([]agent.Model, error) {
	caps := []string{"completion"}
	if f.native {
		caps = append(caps, "tools")
	}
	return []agent.Model{{Name: "fake", Capabilities: caps}}, nil
}

func (f *fakeKyceModel) requests() []agent.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agent.ChatRequest(nil), f.seen...)
}

func nativeToolCall(name, args string) agent.Message {
	var c agent.ToolCall
	c.Function.Name, c.Function.Arguments = name, json.RawMessage(args)
	return agent.Message{Role: "assistant", ToolCalls: []agent.ToolCall{c}}
}

// kyceTestServer is a test server with a fake model and the Kyce data of
// the accounts in a temporary folder.
func kyceTestServer(t *testing.T, m *fakeKyceModel) (*testServer, string) {
	t.Helper()
	ts := newTestServer(t)
	ts.setup()
	dir := t.TempDir()
	ts.server.kyce.model = m
	ts.server.kyce.open = func(name string, create bool) (*os.Root, func(), error) {
		p := filepath.Join(dir, name)
		if create {
			if err := os.MkdirAll(p, 0o700); err != nil {
				return nil, nil, err
			}
		}
		if _, err := os.Stat(p); err != nil {
			return nil, nil, err
		}
		r, err := os.OpenRoot(p)
		return r, func() {}, err
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"models": map[string]any{"text": map[string]any{"name": "fake", "context": 8192}}}); res.StatusCode != 200 {
		t.Fatalf("model: %d %s", res.StatusCode, b)
	}
	return ts, dir
}

// kyceDo is a request of the person from a page of TitanOS.
func (ts *testServer) kyceReq(method, path string, body any) (int, []byte) {
	ts.t.Helper()
	data, _ := json.Marshal(body)
	if body == nil {
		data = nil
	}
	req, _ := http.NewRequest(method, ts.url+path, bytes.NewReader(data))
	req.Header.Set("Origin", ts.url)
	res, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

// kyceWaitRun waits until the run of a chat has ended and returns the chat.
func (ts *testServer) kyceWaitRun(chat string) kyceChatView {
	ts.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, body := ts.kyceReq("GET", "/api/v1/kyce/chats/"+chat, nil)
		var v kyceChatView
		if code != 200 || json.Unmarshal(body, &v) != nil {
			ts.t.Fatalf("chat: %d %s", code, body)
		}
		if v.Live == nil {
			return v
		}
		if time.Now().After(deadline) {
			ts.t.Fatalf("run did not end: %s", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitApproval waits for an open approval card of the person.
func (ts *testServer) waitApproval() kyceApproval {
	ts.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, body := ts.kyceReq("GET", "/api/v1/kyce-app/approvals", nil)
		var list struct {
			Approvals []kyceApproval `json:"approvals"`
		}
		if json.Unmarshal(body, &list) == nil && len(list.Approvals) > 0 {
			return list.Approvals[0]
		}
		time.Sleep(20 * time.Millisecond)
	}
	ts.t.Fatal("no approval card")
	return kyceApproval{}
}

// A question starts a run; the model calls a tool of the layer, the delete
// waits for the person's card, and with the approval the event goes into
// the Kyce trash; the answer, the step and the question stay in the chat.
func TestKyceRunToolApprovalResult(t *testing.T) {
	m := &fakeKyceModel{native: true}
	ts, _ := kyceTestServer(t, m)
	ts.withShare()
	s := ts.server
	pim, _, _ := pimTestStore(t)
	s.opts.PIM = pim
	owner, _ := s.opts.Users.Get("alex")
	if _, err := pim.CreateCollection(store.Calendar, owner.Name, "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Calendar, owner.Name, "termine", "termin.ics", pimEvent("Zahnarzt"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"calendar": "write"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	m.replies = []agent.Message{nativeToolCall("calendar_delete", `{"id":"cal:termine/termin.ics"}`), {Role: "assistant", Content: "Der Termin ist gelöscht."}}
	code, body := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Lösch den Zahnarzt"})
	var started kyceStarted
	if json.Unmarshal(body, &started); code != http.StatusAccepted || started.Chat == "" || started.Run == "" {
		t.Fatalf("start: %d %s", code, body)
	}
	a := ts.waitApproval()
	if a.Tool != "calendar_delete" || !strings.Contains(a.Summary, "Zahnarzt") {
		t.Fatalf("card: %+v", a)
	}
	if _, err := pim.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err != nil {
		t.Fatal("deleted before the approval")
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce-app/approvals/"+a.ID, map[string]bool{"approve": true}); c != 200 {
		t.Fatalf("approve: %d %s", c, b)
	}
	v := ts.kyceWaitRun(started.Chat)
	if _, err := pim.Get(store.Calendar, owner.Name, "termine", "termin.ics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	roles := []string{}
	for _, msg := range v.Messages {
		roles = append(roles, msg.Role)
	}
	last := v.Messages[len(v.Messages)-1]
	if strings.Join(roles, ",") != "user,tool,assistant" || last.Status != "done" || last.Content != "Der Termin ist gelöscht." || v.Messages[1].Tool.State != "done" {
		t.Fatalf("chat: %+v", v.Messages)
	}
	// The tool result went back to the model, and the system prompt carried
	// the snapshot of the memory.
	reqs := m.requests()
	if len(reqs) != 2 || !strings.Contains(reqs[0].Messages[0].Content, "GEDÄCHTNIS (0 % von 2200 Zeichen)") || reqs[1].Messages[len(reqs[1].Messages)-1].Role != "tool" {
		t.Fatalf("requests: %+v", reqs)
	}
	c, b := ts.kyceReq("GET", "/api/v1/kyce-app/trash", nil)
	var trash struct {
		Trash []kyceTrashEntry `json:"trash"`
	}
	if json.Unmarshal(b, &trash); c != 200 || len(trash.Trash) != 1 || trash.Trash[0].Tool != "calendar_delete" {
		t.Fatalf("trash: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce-app/trash/"+trash.Trash[0].ID+"/restore", nil); c != 200 {
		t.Fatalf("restore: %d %s", c, b)
	}
	if _, err := pim.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err != nil {
		t.Fatalf("not back: %v", err)
	}
	// A second question: the earlier turn is the history now.
	m.replies = []agent.Message{{Role: "assistant", Content: "Ja."}}
	code, body = ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/messages", map[string]string{"text": "Wirklich?"})
	if code != http.StatusAccepted {
		t.Fatalf("second: %d %s", code, body)
	}
	ts.kyceWaitRun(started.Chat)
	reqs = m.requests()
	hist := reqs[len(reqs)-1].Messages
	if len(hist) != 4 || hist[1].Content != "Lösch den Zahnarzt" || hist[2].Content != "Der Termin ist gelöscht." || hist[3].Content != "Wirklich?" {
		t.Fatalf("history: %+v", hist)
	}
}

// Denied: nothing happens, the model hears it.
func TestKyceRunDenied(t *testing.T) {
	m := &fakeKyceModel{}
	ts, _ := kyceTestServer(t, m)
	m.replies = []agent.Message{{Role: "assistant", Content: `{"tool":"memory","args":{"target":"user","action":"remove","old":"Tee"}}`}, {Role: "assistant", Content: "Gut, bleibt."}}
	owner, _ := ts.server.opts.Users.Get("alex")
	if err := ts.server.kyceStore(owner).UpdateMemory(func(mem *kyce.Memory) (bool, error) { return true, mem.SetText("user", "Mag Tee.") }); err != nil {
		t.Fatal(err)
	}
	_, body := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Vergiss das mit dem Tee"})
	var started kyceStarted
	json.Unmarshal(body, &started)
	a := ts.waitApproval()
	if a.Tool != "memory" || !strings.Contains(a.Summary, "im Profil löschen") {
		t.Fatalf("card: %+v", a)
	}
	// A page that opens the chat while the run waits gets the card from the
	// live state (seen against the real routes: the step stayed "running").
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, body := ts.kyceReq("GET", "/api/v1/kyce/chats/"+started.Chat, nil)
		var v kyceChatView
		if code != 200 || json.Unmarshal(body, &v) != nil || v.Live == nil {
			t.Fatalf("chat: %d %s", code, body)
		}
		if len(v.Live.Steps) == 1 && v.Live.Steps[0].State == "asking" && v.Live.Steps[0].Approval == a.ID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("live steps: %+v", v.Live.Steps)
		}
		time.Sleep(20 * time.Millisecond)
	}
	ts.kyceReq("POST", "/api/v1/kyce-app/approvals/"+a.ID, map[string]bool{"approve": false})
	v := ts.kyceWaitRun(started.Chat)
	if v.Messages[1].Tool.State != "denied" {
		t.Fatalf("step: %+v", v.Messages[1].Tool)
	}
	mem, _ := ts.server.kyceStore(owner).Memory()
	if mem.User != "Mag Tee." {
		t.Fatal("removed although denied")
	}
	reqs := m.requests()
	if !strings.Contains(reqs[1].Messages[len(reqs[1].Messages)-1].Content, "abgelehnt") {
		t.Fatalf("model not told: %+v", reqs[1].Messages)
	}
}

// The rights decide which tools a run is offered at all, and after foreign
// content every action with an effect asks.
func TestKyceToolsFollowRights(t *testing.T) {
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	s := ts.server
	owner, _ := s.opts.Users.Get("alex")
	names := func() map[string]bool {
		rs := &kyceRunState{id: kyce.NewID()}
		box := s.kyceToolbox(owner, rs, kyce.KindChat, s.kyceStore(owner), func(kyce.Event) {})
		box.all = true
		out := map[string]bool{}
		for _, spec := range box.Specs() {
			out[spec.Function.Name] = true
		}
		return out
	}
	got := names()
	if !got["memory"] || !got["chat_search"] || !got["files_list"] || got["file_delete"] || got["mail_send"] {
		t.Fatalf("defaults: %v", got)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"areas": map[string]string{"files": "write", "agent": "never"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	owner, _ = s.opts.Users.Get("alex")
	got = names()
	if got["memory"] || got["skill_view"] || got["schedule"] || !got["delegate"] || !got["file_delete"] {
		t.Fatalf("agent never: %v", got)
	}
	// The person's never takes a tool away below the ceiling.
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce-app/mine", map[string]any{"choices": map[string]string{"files:delete": "never"}}); c != 200 {
		t.Fatalf("mine: %d %s", c, b)
	}
	if names()["file_delete"] {
		t.Fatal("never still offered")
	}
	box := s.kyceToolbox(owner, &kyceRunState{}, kyce.KindChat, s.kyceStore(owner), func(kyce.Event) {})
	if box.asks("auto", kyceActWrite) || !box.asks("ask", kyceActRead) {
		t.Fatal("choices")
	}
	box.taint()
	if !box.asks("auto", kyceActWrite) || box.asks("auto", kyceActRead) {
		t.Fatal("taint")
	}
	scheduled := s.kyceToolbox(owner, &kyceRunState{}, kyce.KindScheduled, s.kyceStore(owner), func(kyce.Event) {})
	if !scheduled.asks("auto", kyceActDelete) {
		t.Fatal("a scheduled run asks before every effect")
	}
	// A sub-agent never gets memory, skills, schedules or delegate.
	sub := s.kyceToolbox(owner, &kyceRunState{}, "sub", s.kyceStore(owner), func(kyce.Event) {})
	for _, spec := range sub.Specs() {
		if kyce.NotDelegated[spec.Function.Name] {
			t.Fatalf("sub-agent got %s", spec.Function.Name)
		}
	}
	// An unknown tool, or one put at never, is refused when called anyway.
	if st := box.Call(context.Background(), "file_delete", json.RawMessage(`{"path":"x"}`)); st.State != "refused" {
		t.Fatalf("never called: %+v", st)
	}
}

// chat_search taints the run: a skill is not written after it.
func TestKyceChatSearchTaintsAndSkillsRefuse(t *testing.T) {
	m := &fakeKyceModel{native: true}
	ts, _ := kyceTestServer(t, m)
	s := ts.server
	owner, _ := s.opts.Users.Get("alex")
	_, err := s.kyceStore(owner).UpdateChat("", true, func(c *kyce.Chat) error {
		c.Title, c.Kind = "Kuchen", kyce.KindChat
		c.Messages = []kyce.Message{{Role: "user", Run: "r1", Content: "Rezept Apfelkuchen?", Time: time.Now()}, {Role: "assistant", Run: "r1", Content: "Mit Zimt.", Status: "done", Time: time.Now()}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rs := &kyceRunState{id: kyce.NewID()}
	box := s.kyceToolbox(owner, rs, kyce.KindChat, s.kyceStore(owner), func(kyce.Event) {})
	st := box.Call(context.Background(), "chat_search", json.RawMessage(`{"query":"Apfelkuchen"}`))
	if st.State != "done" || !strings.Contains(st.Result, "Mit Zimt.") || !box.tainted() {
		t.Fatalf("search: %+v", st)
	}
	skill := "---\nname: kuchen\ndescription: Backen\nversion: 1\ntags: [x]\n---\n## Wann\n"
	args, _ := json.Marshal(map[string]string{"action": "create", "content": skill})
	if st := box.Call(context.Background(), "skill_manage", args); st.State != "refused" {
		t.Fatalf("skill after foreign content: %+v", st)
	}
}

// The stop of a chat ends its run; the account's emergency stop keeps new
// ones from starting; the administrator's stop holds the whole NAS.
func TestKyceStops(t *testing.T) {
	m := &fakeKyceModel{replies: []agent.Message{{Content: "WAIT"}}}
	ts, _ := kyceTestServer(t, m)
	_, body := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Lange Aufgabe"})
	var started kyceStarted
	json.Unmarshal(body, &started)
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/messages", map[string]string{"text": "Noch was"}); c != http.StatusConflict || errorCode(t, b) != "kyce_busy" {
		t.Fatalf("second run in the same chat: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/stop", nil); c != 200 || !strings.Contains(string(b), `"ended":1`) {
		t.Fatalf("stop: %d %s", c, b)
	}
	v := ts.kyceWaitRun(started.Chat)
	if last := v.Messages[len(v.Messages)-1]; last.Status != "stopped" {
		t.Fatalf("status: %+v", last)
	}
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": true}); c != 200 {
		t.Fatalf("emergency stop: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Hallo"}); c != http.StatusConflict || errorCode(t, b) != "kyce_stopped" {
		t.Fatalf("started while stopped: %d %s", c, b)
	}
	ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": false})
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"stopped": true}); res.StatusCode != 200 || !strings.Contains(string(b), `"stopped":true`) {
		t.Fatalf("admin stop: %d %s", res.StatusCode, b)
	}
	_, b := ts.kyceReq("GET", "/api/v1/kyce/state", nil)
	if !strings.Contains(string(b), `"adminStopped":true`) || !strings.Contains(string(b), `"ready":false`) {
		t.Fatalf("state: %s", b)
	}
}

// A run that was going on when titand ended reads as interrupted.
func TestKyceInterruptedRun(t *testing.T) {
	ts, _ := kyceTestServer(t, &fakeKyceModel{})
	owner, _ := ts.server.opts.Users.Get("alex")
	c, err := ts.server.kyceStore(owner).UpdateChat("", true, func(c *kyce.Chat) error {
		c.Title, c.Kind = "x", kyce.KindChat
		c.Messages = []kyce.Message{{Role: "user", Run: "aaaaaaaaaaaaaaaa", Content: "x"}, {Role: "assistant", Run: "aaaaaaaaaaaaaaaa", Status: "running"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := ts.kyceWaitRun(c.ID)
	if v.Messages[1].Status != "interrupted" {
		t.Fatalf("status: %+v", v.Messages[1])
	}
}

// Memory, skills, schedules and chats over the routes of the page.
func TestKyceDataRoutes(t *testing.T) {
	m := &fakeKyceModel{}
	ts, _ := kyceTestServer(t, m)
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/memory", map[string]string{"target": "user", "text": "Mag Tee.\n§\nWohnt in Bonn."}); c != 200 || !strings.Contains(string(b), "Wohnt in Bonn.") {
		t.Fatalf("memory: %d %s", c, b)
	}
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/memory", map[string]string{"target": "user", "text": strings.Repeat("x", 1376)}); c != 400 || errorCode(t, b) != "kyce_invalid" {
		t.Fatalf("too long: %d %s", c, b)
	}
	skill := "---\nname: abend\ndescription: Abendroutine\nversion: 1\ntags: [haus]\n---\n## Wann\nAbends\n"
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/skills", map[string]string{"content": skill}); c != 201 {
		t.Fatalf("skill: %d %s", c, b)
	}
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/skills/abend", map[string]string{"content": strings.Replace(skill, "name: abend", "name: nacht", 1)}); c != 200 || !strings.Contains(string(b), `"name":"nacht"`) {
		t.Fatalf("rename: %d %s", c, b)
	}
	if c, _ := ts.kyceReq("GET", "/api/v1/kyce/skills/abend", nil); c != 404 {
		t.Fatalf("old name: %d", c)
	}
	if c, b := ts.kyceReq("GET", "/api/v1/kyce/skills", nil); c != 200 || !strings.Contains(string(b), `"chars"`) {
		t.Fatalf("skills: %d %s", c, b)
	}
	if c, _ := ts.kyceReq("DELETE", "/api/v1/kyce/skills/nacht", nil); c != 204 {
		t.Fatalf("delete skill: %d", c)
	}
	code, body := ts.kyceReq("POST", "/api/v1/kyce/schedules", map[string]any{"when": "every 14m", "prompt": "x"})
	if code != 400 || !strings.Contains(string(body), "15 Minuten") {
		t.Fatalf("too often: %d %s", code, body)
	}
	code, body = ts.kyceReq("POST", "/api/v1/kyce/schedules", map[string]any{"when": "daily 07:30", "prompt": "Wetter", "title": "Wetter"})
	var x kyceScheduleView
	if json.Unmarshal(body, &x); code != 201 || x.ID == "" || x.Next.IsZero() {
		t.Fatalf("schedule: %d %s", code, body)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/schedules/"+x.ID+"/pause", nil); c != 200 || !strings.Contains(string(b), `"paused":true`) {
		t.Fatalf("pause: %d %s", c, b)
	}
	m.replies = []agent.Message{{Role: "assistant", Content: "Sonnig."}}
	code, body = ts.kyceReq("POST", "/api/v1/kyce/schedules/"+x.ID+"/run", nil)
	var ran struct {
		Chat string `json:"chat"`
	}
	if json.Unmarshal(body, &ran); code != 202 || ran.Chat == "" {
		t.Fatalf("run: %d %s", code, body)
	}
	v := ts.kyceWaitRun(ran.Chat)
	if v.Kind != kyce.KindScheduled || v.Title != "Geplant · Wetter" || v.Messages[len(v.Messages)-1].Content != "Sonnig." {
		t.Fatalf("scheduled chat: %+v", v.Chat)
	}
	// The scheduled run had no history and was told it runs alone.
	reqs := m.requests()
	if sys := reqs[len(reqs)-1].Messages[0].Content; !strings.Contains(sys, "GEPLANTER LAUF") {
		t.Fatalf("system: %s", sys)
	}
	if c, b := ts.kyceReq("GET", "/api/v1/kyce/chats?q=Wetter", nil); c != 200 || !strings.Contains(string(b), ran.Chat) {
		t.Fatalf("search: %d %s", c, b)
	}
	if c, b := ts.kyceReq("PATCH", "/api/v1/kyce/chats/"+ran.Chat, map[string]any{"title": "Morgens", "pinned": true}); c != 200 || !strings.Contains(string(b), `"pinned":true`) {
		t.Fatalf("patch: %d %s", c, b)
	}
	if c, _ := ts.kyceReq("DELETE", "/api/v1/kyce/chats/"+ran.Chat, nil); c != 204 {
		t.Fatalf("delete chat: %d", c)
	}
	if c, _ := ts.kyceReq("DELETE", "/api/v1/kyce/schedules/"+x.ID, nil); c != 204 {
		t.Fatalf("delete schedule: %d", c)
	}
	// Another origin cannot change anything.
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/kyce/chats", strings.NewReader(`{"text":"x"}`))
	req.Header.Set("Origin", "https://kyce-1.example")
	if res, err := ts.client.Do(req); err != nil || res.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: %v %v", res, err)
	}
}

// Due schedules start on their own, missed ones once.
func TestKyceScheduler(t *testing.T) {
	m := &fakeKyceModel{}
	ts, _ := kyceTestServer(t, m)
	s := ts.server
	owner, _ := s.opts.Users.Get("alex")
	st := s.kyceStore(owner)
	x, err := st.CreateSchedule(kyce.ScheduleArgs{When: "in 1h", Prompt: "Erinnere mich", Title: "Merker"}, "", time.Now(), s.kyceZone())
	if err != nil {
		t.Fatal(err)
	}
	s.kyceScheduleDue(time.Now())
	if list, _ := st.Schedules(); len(list) != 1 {
		t.Fatal("ran before it was due")
	}
	s.kyceScheduleDue(x.Next.Add(time.Minute))
	if list, _ := st.Schedules(); len(list) != 0 {
		t.Fatalf("a one-time schedule stays: %+v", list)
	}
	chats, _ := st.Chats()
	if len(chats) != 1 || chats[0].Kind != kyce.KindScheduled {
		t.Fatalf("chats: %+v", chats)
	}
	ts.kyceWaitRun(chats[0].ID)
}

// Home Assistant's question goes to the built-in Kyce of the chosen
// account, which answers in plain words; what needs an approval is refused
// at once.
func TestKyceAssistBuiltIn(t *testing.T) {
	m := &fakeKyceModel{}
	ts, _ := kyceTestServer(t, m)
	s := ts.server
	if _, ok := s.kyceAssist(context.Background(), "Ist das Licht an?"); ok {
		t.Fatal("answered without a chosen account")
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"assist": "alex"}); res.StatusCode != 200 {
		t.Fatalf("choose: %d %s", res.StatusCode, b)
	}
	m.replies = []agent.Message{{Role: "assistant", Content: "Das **Licht** ist an."}}
	answer, ok := s.kyceAssist(context.Background(), "Ist das Licht an?")
	if !ok || answer != "Das Licht ist an." {
		t.Fatalf("answer %q %v", answer, ok)
	}
	if sys := m.requests()[0].Messages[0].Content; !strings.Contains(sys, "Home Assistant") {
		t.Fatalf("system: %s", sys)
	}
	// Over the Ollama route with the key.
	m.replies = []agent.Message{{Role: "assistant", Content: `{"tool":"memory","args":{"target":"user","action":"remove","old":"x"}}`}, {Role: "assistant", Content: "Das geht nur in TitanOS."}}
	key := s.kyceApp().AssistKey
	req, _ := http.NewRequest("POST", ts.url+assistPrefix+"/api/chat", strings.NewReader(`{"messages":[{"role":"user","content":"Vergiss x"}],"stream":false}`))
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(data), "Das geht nur in TitanOS.") {
		t.Fatalf("ollama route: %d %s", res.StatusCode, data)
	}
	_, list := ts.kyceReq("GET", "/api/v1/kyce-app/approvals", nil)
	if strings.Contains(string(list), `"id"`) {
		t.Fatalf("an approval card from a voice question: %s", list)
	}
	owner, _ := s.opts.Users.Get("alex")
	chats, _ := s.kyceStore(owner).Chats()
	if len(chats) != 1 || chats[0].Kind != kyce.KindAssist || chats[0].Title != "Home Assistant" {
		t.Fatalf("assist chat: %+v", chats)
	}
	// Stopped: said in words.
	ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": true})
	if answer, _ := s.kyceAssist(context.Background(), "Hallo"); answer != "Kyce ist gerade angehalten." {
		t.Fatalf("stopped: %q", answer)
	}
}

// Deleting an account removes its Kyce data; a new account of the same
// name starts in another folder.
func TestKyceForgetAccount(t *testing.T) {
	ts, dir := kyceTestServer(t, &fakeKyceModel{})
	ts.withShare()
	s := ts.server
	s.kyce.open = nil // the real folder below .titanos/kyce-agent
	owner, _ := s.opts.Users.Get("alex")
	if err := s.kyceStore(owner).UpdateMemory(func(m *kyce.Memory) (bool, error) { return true, m.SetText("user", "x") }); err != nil {
		t.Fatal(err)
	}
	_ = dir
	root, release, err := s.kyceOpenFeature()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(kyceAccountDir(owner) + "/memory.json"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(root.Name(), filepath.Join(".titanos", "kyce-agent")) {
		t.Fatalf("folder: %s", root.Name())
	}
	root.Close()
	release()
	again := owner
	again.Created = owner.Created.Add(time.Second)
	if kyceAccountDir(again) == kyceAccountDir(owner) || !strings.HasPrefix(kyceAccountDir(owner), "alex-") {
		t.Fatal("folder not bound to the account's creation")
	}
	s.kyceForget(owner)
	root, release, _ = s.kyceOpenFeature()
	defer release()
	defer root.Close()
	if _, err := root.Stat(kyceAccountDir(owner)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
	_ = auth.User{}
}

// An administrator switches Kyce off for one account (owner 09.12.2026):
// its runs end, nothing starts, the state says why, the person's own stop
// cannot switch it on, speech and the panels follow (kyceOn), Home
// Assistant says it in words. Only an owner switches an owner.
func TestKyceOffForAccount(t *testing.T) {
	m := &fakeKyceModel{replies: []agent.Message{{Content: "WAIT"}}}
	ts, _ := kyceTestServer(t, m)
	s := ts.server
	alex, _ := s.opts.Users.Get("alex")
	_, body := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Lange Aufgabe"})
	var started kyceStarted
	json.Unmarshal(body, &started)
	if !s.servicesArea().kyceOn(alex) {
		t.Fatal("kyceOn false before")
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"off": true}); res.StatusCode != 200 || !strings.Contains(string(b), `"off":true`) {
		t.Fatalf("switch off: %d %s", res.StatusCode, b)
	}
	if v := ts.kyceWaitRun(started.Chat); v.Messages[len(v.Messages)-1].Status != "stopped" {
		t.Fatalf("run not ended: %+v", v.Messages[len(v.Messages)-1])
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats", map[string]string{"text": "Hallo"}); c != http.StatusConflict || errorCode(t, b) != "kyce_off" {
		t.Fatalf("started while off: %d %s", c, b)
	}
	if c, b := ts.kyceReq("POST", "/api/v1/kyce/chats/"+started.Chat+"/messages", map[string]string{"text": "Hallo"}); c != http.StatusConflict || errorCode(t, b) != "kyce_off" {
		t.Fatalf("sent while off: %d %s", c, b)
	}
	state := func() map[string]any {
		t.Helper()
		_, b := ts.kyceReq("GET", "/api/v1/kyce/state", nil)
		var v map[string]any
		if json.Unmarshal(b, &v) != nil {
			t.Fatalf("state: %s", b)
		}
		return v
	}
	if v := state(); v["off"] != true || v["ready"] != false || v["stopped"] != false {
		t.Fatalf("state while off: %v", v)
	}
	// The person's stop switches only their own stop.
	ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": true})
	if c, b := ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": false}); c != 200 {
		t.Fatalf("own stop: %d %s", c, b)
	}
	if v := state(); v["off"] != true || v["ready"] != false {
		t.Fatalf("own stop cleared off: %v", v)
	}
	if !s.kyceOff(alex) || !s.kyceStopped(alex) {
		t.Fatal("off not kept")
	}
	if s.servicesArea().kyceOn(alex) || !s.servicesArea().kyceApp(alex) {
		t.Fatal("kyceOn true while off, or the program hidden")
	}
	if s.kyceChoice(alex, "calendar", kyceActRead) != "never" || s.kyceAllows(alex, "mail.search", false) {
		t.Fatal("rights while off")
	}
	// The ceilings stay saved and shown.
	if res, b := ts.request("GET", "/api/v1/kyce-app/accounts/alex", nil); res.StatusCode != 200 || !strings.Contains(string(b), `"mail":"read"`) {
		t.Fatalf("view: %s", b)
	}
	// Speech follows kyceOn.
	if res, b := ts.request("GET", "/api/v1/services/state", nil); res.StatusCode != 200 || !strings.Contains(string(b), `"kyce":false`) || !strings.Contains(string(b), `"kyceApp":true`) {
		t.Fatalf("services: %s", b)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"assist": "alex"}); res.StatusCode != 200 {
		t.Fatalf("assist: %d %s", res.StatusCode, b)
	}
	if answer, _ := s.kyceAssist(context.Background(), "Hallo"); answer != "Kyce ist für dieses Konto ausgeschaltet." {
		t.Fatalf("assist while off: %q", answer)
	}
	// Left out stays; false switches on again.
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"areas": map[string]string{}}); res.StatusCode != 200 || !strings.Contains(string(b), `"off":true`) {
		t.Fatalf("off left out: %d %s", res.StatusCode, b)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"off": false}); res.StatusCode != 200 || !strings.Contains(string(b), `"off":false`) {
		t.Fatalf("switch on: %d %s", res.StatusCode, b)
	}
	if v := state(); v["off"] != false || v["ready"] != true || !s.servicesArea().kyceOn(alex) {
		t.Fatalf("state after on: %v", v)
	}
	// The own stop and the NAS stop take kyceOn too.
	ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": true})
	if s.servicesArea().kyceOn(alex) {
		t.Fatal("kyceOn true while stopped by the person")
	}
	ts.kyceReq("PUT", "/api/v1/kyce/stop", map[string]bool{"stopped": false})
	ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"stopped": true})
	if s.servicesArea().kyceOn(alex) {
		t.Fatal("kyceOn true while stopped for the NAS")
	}
	ts.request("PUT", "/api/v1/kyce-app/settings", map[string]any{"stopped": false})
	// An administrator does not switch the owner, but a user.
	admin := ts.signIn("chris", auth.RoleAdmin)
	if res, b := ts.do(admin, "PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"off": true}); res.StatusCode != http.StatusForbidden {
		t.Fatalf("administrator switched the owner: %d %s", res.StatusCode, b)
	}
	if s.kyceOff(alex) {
		t.Fatal("owner switched off by an administrator")
	}
	if _, err := ts.users.Create("gast", testPassword, auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	if res, b := ts.do(admin, "PUT", "/api/v1/kyce-app/accounts/gast", map[string]any{"off": true}); res.StatusCode != 200 || !strings.Contains(string(b), `"off":true`) {
		t.Fatalf("administrator switched a user: %d %s", res.StatusCode, b)
	}
}
