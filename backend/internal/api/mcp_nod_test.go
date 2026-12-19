package api

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/nod"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// mcpNodServer is the PIM test server with a Nod for alex and the token of
// that Nod (agent "nod", scopes from its rights).
func mcpNodServer(t *testing.T) (*testServer, auth.User, string) {
	t.Helper()
	ts, owner := mcpPIMServer(t)
	if err := ts.store.WriteJSON("nod/settings.json", map[string]any{"accounts": map[string]any{
		owner.Name: map[string]any{"user": owner.Name, "id": "ab12cd34ef", "port": 4310, "since": time.Now()},
	}}); err != nil {
		t.Fatal(err)
	}
	m := &nod.Manager{Store: ts.store, Engine: nodTestEngine{}, DockerRoot: func() string { return "" },
		Lookup: func(string) (nod.Account, bool) { return nod.Account{}, false }, URL: func(string) string { return "" }}
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	ts.server.opts.Nod = m
	// Many calls in a row: the bucket of the token refills between them.
	clock := time.Now()
	ts.server.mcp.mu.Lock()
	ts.server.mcp.now = func() time.Time { clock = clock.Add(time.Minute); return clock }
	ts.server.mcp.mu.Unlock()
	wait := nodApprovalWait
	nodApprovalWait = 50 * time.Millisecond
	t.Cleanup(func() { nodApprovalWait = wait })
	_, plain, err := ts.server.tokens.CreateAgent(owner, "Nod", "nod", ts.server.nodScopes(owner))
	if err != nil {
		t.Fatal(err)
	}
	return ts, owner, plain
}

// nodChoices sets the one set of rights (2.03) for every area and kind of
// action, as an administrator under Users › account › Nod.
func (ts *testServer) nodChoices(u auth.User, choice string) {
	ts.t.Helper()
	choices := map[string]string{}
	for _, a := range nodAreas {
		if a.Admin && !u.Role.CanAdminister() {
			continue
		}
		for _, act := range nodAreaActions(a) {
			choices[a.ID+":"+act] = choice
		}
	}
	if code, body := ts.nodPut("/api/v1/users/"+u.Name+"/nod/rights", map[string]any{"rights": choices}); code != 200 {
		ts.t.Fatalf("rights %s: %d %s", choice, code, body)
	}
}

// nodRan waits until TitanOS has run (or refused) the decided call.
func (ts *testServer) nodRan(id string) {
	ts.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := &ts.server.kyceAppSt
		st.mu.Lock()
		a := st.approvals[id]
		done := a == nil || a.result != nil
		st.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	ts.t.Fatalf("approval %s did not run", id)
}

// openApproval is the newest open approval of Nod for the signed-in owner.
func (ts *testServer) openApproval(tool string) string {
	ts.t.Helper()
	res, body := ts.request("GET", "/api/v1/kyce-app/approvals", nil)
	var out struct {
		Approvals []kyceApproval `json:"approvals"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &out) != nil {
		ts.t.Fatalf("approvals: %d %s", res.StatusCode, body)
	}
	for _, a := range out.Approvals {
		if a.Tool == tool && a.By == nodAgent {
			return a.ID
		}
	}
	ts.t.Fatalf("no open approval for %s: %s", tool, body)
	return ""
}

func (ts *testServer) decide(id string, approve bool) {
	ts.t.Helper()
	data, _ := json.Marshal(map[string]any{"approve": approve})
	req, _ := http.NewRequest("POST", ts.url+"/api/v1/kyce-app/approvals/"+id, strings.NewReader(string(data)))
	req.Header.Set("Origin", ts.url)
	req.Header.Set("Content-Type", "application/json")
	res, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		ts.t.Fatalf("decide %s: %d", id, res.StatusCode)
	}
}

var nodExample = regexp.MustCompile(`Beispiel: (\{.*?\})(?:\s|$)`)

// exampleArgs are the arguments of the example in a tool's description, {}
// without one: the examples are what a small model copies, so they must be
// accepted by the tool's own schema.
func exampleArgs(description string) map[string]any {
	args := map[string]any{}
	if m := nodExample.FindStringSubmatch(description); m != nil {
		_ = json.Unmarshal([]byte(m[1]), &args)
	}
	return args
}

// Every tool of the Nod's token is called once under each kind of rights:
// never refuses with the cause, reading runs at allow, a change at ask
// waits for the person and runs only after the approval, a denial ends it.
func TestMCPNodEveryTool(t *testing.T) {
	ts, owner, token := mcpNodServer(t)
	list := ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil))
	tools := list.msg["result"].(map[string]any)["tools"].([]any)
	names := mcpToolNames(t, list)
	// Mail, Notes and Home Assistant are not set up in this test server
	// (TestMCPPIM* and the Kyce tests cover their tools).
	for _, want := range []string{"files_list", "file_read", "file_write", "calendar_search", "calendar_create", "contacts_search",
		"tasks_list", "weather", "web_search", "web_read", "notify", "docs_search", "system_status",
		"storage_overview", "docker_list", "container_action", "vm_list", "vm_action", "lxc_list", "power_action", "update_action"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s missing for the Nod of an owner: %v", want, names)
		}
	}
	for _, bad := range []string{"memory_save", "skill_create", "schedule_create", "volume_create", "account_action", "plugin_install", "firewall_rule_add"} {
		if slices.Contains(names, bad) {
			t.Errorf("%s offered to Nod", bad)
		}
	}
	type entry struct {
		name, act, description string
		web                    bool
	}
	var all []entry
	for _, v := range tools {
		tool := v.(map[string]any)
		if tool["name"] == "pending_result" {
			continue // 2.03: no area, always there
		}
		meta := tool["_meta"].(map[string]any)
		d := tool["description"].(string)
		if !strings.Contains(d, "Bereich:") || !strings.Contains(d, "Wartet auf Bestätigung") {
			t.Errorf("%s: description without area or rule: %s", tool["name"], d)
		}
		all = append(all, entry{tool["name"].(string), meta["titanos/act"].(string), d, tool["annotations"].(map[string]any)["openWorldHint"] == true})
	}

	// Never: every tool refuses with the cause. 2.03: the tools stay listed,
	// so a change of the rights counts at once (Nod keeps its list).
	ts.nodChoices(owner, "never")
	if left := mcpToolNames(t, ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil))); len(left) != len(all)+1 {
		t.Errorf("tools at never: %d, want %d listed", len(left), len(all)+1)
	}
	for _, e := range all {
		text, isErr, _ := ts.mcpCall(token, e.name, exampleArgs(e.description))
		if !isErr || !strings.Contains(text, "„Nie“") {
			t.Errorf("%s at never: %v %q", e.name, isErr, text)
		}
	}

	// Allow: every reading tool runs (the internet and measurements stay
	// out of the test) and answers clearly.
	ts.nodChoices(owner, "auto")
	for _, e := range all {
		if e.act != kyceActRead || e.web || slices.Contains([]string{"ping", "speedtest", "web_search", "web_read", "web_research", "weather", "football"}, e.name) {
			continue
		}
		text, isErr, _ := ts.mcpCall(token, e.name, exampleArgs(e.description))
		if text == "" || isErr && !strings.HasPrefix(text, "Fehler") {
			t.Errorf("%s at allow: %v %q", e.name, isErr, text)
		}
		if strings.Contains(text, "Wartet auf Bestätigung") {
			t.Errorf("%s waited at allow", e.name)
		}
	}

	// Ask: every tool waits for the person, nothing runs; a denial ends it.
	ts.nodChoices(owner, "ask")
	for _, e := range all {
		text, isErr, _ := ts.mcpCall(token, e.name, exampleArgs(e.description))
		if isErr && strings.HasPrefix(text, "Fehler: falsche Argumente") {
			t.Errorf("%s: its own example is refused: %s", e.name, text)
			continue
		}
		if isErr {
			// The plan refused (no such item in the test data): nothing
			// to ask; the answer still says why.
			if !strings.HasPrefix(text, "Fehler") {
				t.Errorf("%s at ask: %q", e.name, text)
			}
			continue
		}
		if !strings.HasPrefix(text, "Wartet auf Bestätigung") {
			t.Errorf("%s at ask did not wait: %q", e.name, text)
			continue
		}
		id := ts.openApproval(e.name)
		ts.decide(id, false)
		// 2.03: the next call of the same tool hears the denial once …
		if text, isErr, _ := ts.mcpCall(token, e.name, exampleArgs(e.description)); !isErr || !strings.Contains(text, "abgelehnt") {
			t.Errorf("%s after a denial: the refusal expected, got %v %q", e.name, isErr, text)
		}
		// … and the one after it asks again.
		if text, isErr, _ := ts.mcpCall(token, e.name, exampleArgs(e.description)); !strings.HasPrefix(text, "Wartet auf Bestätigung") || isErr {
			t.Errorf("%s after the refusal: a new question expected, got %v %q", e.name, isErr, text)
		}
		ts.decide(ts.openApproval(e.name), false)
		ts.mcpCall(token, e.name, exampleArgs(e.description))
	}

	// Ask with the approval: TitanOS runs it itself; the same call again,
	// with other field order and default values, gets the result.
	event := map[string]any{"title": "Friseur", "start": "2026-11-12T10:00", "calendar": "Termine"}
	if text, _, _ := ts.mcpCall(token, "calendar_create", event); !strings.HasPrefix(text, "Wartet auf Bestätigung") {
		t.Fatalf("create at ask: %s", text)
	}
	id := ts.openApproval("calendar_create")
	ts.decide(id, true)
	ts.nodRan(id)
	if text, isErr, _ := ts.mcpCall(token, "calendar_create", map[string]any{"calendar": "Termine ", "start": "2026-11-12T10:00", "title": "Friseur", "notes": ""}); isErr || strings.Contains(text, "Wartet") {
		t.Fatalf("create after the approval: %v %s", isErr, text)
	}
	ts.nodChoices(owner, "auto")
	if text, _, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01", "query": "Friseur"}); !strings.Contains(text, "Friseur") {
		t.Fatalf("approved event not there: %s", text)
	}
	ts.nodChoices(owner, "ask")
	// An approval is used once: the same call asks again.
	if text, _, _ := ts.mcpCall(token, "calendar_create", event); !strings.HasPrefix(text, "Wartet auf Bestätigung") {
		t.Fatalf("approval used twice: %s", text)
	}
	// A denial while the call waits is answered at once.
	del := map[string]any{"id": "cal:termine/termin.ics"}
	if text, _, _ := ts.mcpCall(token, "calendar_delete", del); !strings.HasPrefix(text, "Wartet") {
		t.Fatalf("delete at ask: %s", text)
	}
	ts.decide(ts.openApproval("calendar_delete"), false)
	if _, err := ts.server.opts.PIM.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err != nil {
		t.Fatalf("deleted although denied: %v", err)
	}
	// Results from mail, files and the web are marked as foreign.
	ts.nodChoices(owner, "auto")
	if text, _, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01"}); !strings.HasPrefix(text, "FREMDER INHALT") {
		t.Errorf("calendar content not marked foreign: %.80s", text)
	}
	if text, _, _ := ts.mcpCall(token, "system_status", map[string]any{}); strings.HasPrefix(text, "FREMDER INHALT") {
		t.Errorf("own state marked foreign: %.80s", text)
	}
}

// Rights saved before 2.03 (ceiling and the person's choice) apply as the
// stricter of both; the scopes of the token follow the role, the tools at
// never stay listed and refuse; an ordinary MCP token keeps its catalog
// with confirm=true.
func TestMCPNodCeilingAndScopes(t *testing.T) {
	ts, owner, token := mcpNodServer(t)
	scopes := ts.server.nodScopes(owner)
	for _, want := range []string{"mcp", "files:read", "files:write", "pim:read", "pim:write", "system:read", "system:write", "docker:read", "docker:write", "vms:read", "vms:write"} {
		if !slices.Contains(scopes, want) {
			t.Errorf("scope %s missing: %v", want, scopes)
		}
	}
	if res, body := ts.request("PUT", "/api/v1/users/"+owner.Name+"/nod/rights", map[string]any{"rights": map[string]string{"calendar:write": "never"}}); res.StatusCode != http.StatusForbidden {
		// Without Origin from TitanOS the change is refused.
		t.Fatalf("rights without origin: %d %s", res.StatusCode, body)
	}
	// As saved by 2.02: ceilings in the form before 2.02, the person's auto.
	person := map[string]string{}
	for _, a := range nodAreas {
		for _, act := range nodAreaActions(a) {
			person[a.ID+":"+act] = "auto"
		}
	}
	ts.setNodRights(owner, kyceAccountRights{Areas: map[string]kyceLevel{"calendar": "read", "mail:send": "never", "docker": "never"}, Person: person})
	if c := ts.server.nodChoice(owner, "calendar", kyceActWrite); c != "never" {
		t.Errorf("calendar write at ceiling read: %s", c)
	}
	if c := ts.server.nodChoice(owner, "mail", kyceActSend); c != "never" {
		t.Errorf("mail send switched off: %s", c)
	}
	if c := ts.server.nodChoice(owner, "mail", kyceActWrite); c != "auto" {
		t.Errorf("mail write: %s", c)
	}
	names := mcpToolNames(t, ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil)))
	for _, n := range []string{"calendar_create", "docker_list", "calendar_search", "pending_result"} {
		if !slices.Contains(names, n) {
			t.Errorf("%s not listed: %v", n, names)
		}
	}
	for _, n := range []string{"calendar_create", "docker_list"} {
		if text, isErr, _ := ts.mcpCall(token, n, map[string]any{"title": "X", "start": "2026-11-12T10:00"}); !isErr || !strings.Contains(text, "„Nie“") {
			t.Errorf("%s at never: %v %q", n, isErr, text)
		}
	}
	// An ordinary token: the catalog under Kyce's rights as before.
	plain := ts.mcpToken("alex", "mcp", "pim:read", "pim:write")
	if text, isErr, _ := ts.mcpCall(plain, "calendar_delete", map[string]any{"id": "cal:termine/termin.ics"}); !isErr || !strings.Contains(text, "Settings › Kyce") {
		t.Errorf("ordinary token: %s", text)
	}
	// A user's Nod has no administrators' areas.
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	anna, _ := ts.users.Get("anna")
	for _, s := range ts.server.nodScopes(anna) {
		if auth.AdminScope(s) {
			t.Errorf("user's Nod has %s", s)
		}
	}
	for _, a := range ts.server.nodRightsView(anna) {
		if a.Admin {
			t.Errorf("user sees area %s", a.ID)
		}
	}
}

// The scope a tool needs (nodScopeOf) is in the token whenever the rights
// allow its area and action at all, for every choice.
func TestMCPNodScopesFitRights(t *testing.T) {
	ts, owner, _ := mcpNodServer(t)
	for _, choice := range []string{"auto", "ask", "never"} {
		ts.nodChoices(owner, choice)
		scopes := ts.server.nodScopes(owner)
		for _, a := range nodAreas {
			for _, act := range nodAreaActions(a) {
				if ts.server.nodChoice(owner, a.ID, act) == "never" {
					continue
				}
				if need := nodScopeOf(a.ID, act); !slices.Contains(scopes, need) {
					t.Errorf("%s: %s:%s needs %s, token has %v", choice, a.ID, act, need, scopes)
				}
			}
		}
	}
}
