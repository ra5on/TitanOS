package api

import (
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// legacyNodChoice is nodChoice as it was before 2.02 (ceilings per area and
// single actions off): saved rights must mean the same afterwards.
func legacyNodChoice(r kyceAccountRights, has bool, u auth.User, areaID, action string) string {
	a, ok := nodAreaByID(areaID)
	if !ok || !slices.Contains(nodAreaActions(a), action) {
		return "never"
	}
	ceiling := kyceNever
	if !a.Admin || u.Role.CanAdminister() {
		ceiling = a.Default
		if has {
			if l, ok := r.Areas[areaID]; ok && l.valid() {
				ceiling = l
			}
		}
		if ceiling == kyceWrite && !a.Write {
			ceiling = kyceRead
		}
	}
	if ceiling == kyceNever || action != kyceActRead && ceiling != kyceWrite {
		return "never"
	}
	if !has {
		r = kyceAccountRights{}
	}
	if r.Areas[areaID+":"+action] == kyceNever {
		return "never"
	}
	pick := func(action string) string {
		if c := r.Person[areaID+":"+action]; c == "ask" || c == "never" || c == "auto" {
			return c
		}
		if action == kyceActRead {
			return "auto"
		}
		return "ask"
	}
	if action != kyceActRead && slices.Contains(nodAreaActions(a), kyceActRead) && pick(kyceActRead) == "never" {
		return "never"
	}
	return pick(action)
}

// nodPut is a PUT from the pages of TitanOS (with Origin).
func (ts *testServer) nodPut(path string, body any) (int, []byte) {
	ts.t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest("PUT", ts.url+path, strings.NewReader(string(data)))
	req.Header.Set("Origin", ts.url)
	req.Header.Set("Content-Type", "application/json")
	res, err := ts.client.Do(req)
	if err != nil {
		ts.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func (ts *testServer) setNodRights(u auth.User, r kyceAccountRights) {
	ts.t.Helper()
	r.Created = u.Created
	if err := ts.server.kyceAppSave(func(v *kyceAppSettings) {
		if v.Nod == nil {
			v.Nod = map[string]kyceAccountRights{}
		}
		v.Nod[u.Name] = r
	}); err != nil {
		ts.t.Fatal(err)
	}
}

// Rights saved in the form before 2.02 mean exactly the same: every area,
// action and account role, random ceilings, actions off and choices.
func TestNodRightsLegacyUnchanged(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	anna, _ := ts.users.Get("anna")
	rng := rand.New(rand.NewSource(202))
	levels := []kyceLevel{"", kyceNever, kyceRead, kyceWrite}
	choices := []string{"", "never", "ask", "auto"}
	for i := 0; i < 400; i++ {
		u := owner
		if i%3 == 0 {
			u = anna
		}
		has := i%17 != 0
		r := kyceAccountRights{Areas: map[string]kyceLevel{}, Person: map[string]string{}}
		for _, a := range nodAreas {
			if l := levels[rng.Intn(len(levels))]; l != "" {
				r.Areas[a.ID] = l
			}
			for _, act := range nodAreaActions(a) {
				if rng.Intn(4) == 0 {
					r.Areas[a.ID+":"+act] = kyceNever
				}
				if c := choices[rng.Intn(len(choices))]; c != "" {
					r.Person[a.ID+":"+act] = c
				}
			}
		}
		if has {
			ts.setNodRights(u, r)
		} else {
			ts.setNodRights(u, kyceAccountRights{})
		}
		for _, a := range nodAreas {
			for _, act := range nodAreaActions(a) {
				want := legacyNodChoice(r, has, u, a.ID, act)
				if got := ts.server.nodChoice(u, a.ID, act); got != want {
					t.Fatalf("run %d %s %s:%s: %s, before 2.02 %s (rights %+v)", i, u.Name, a.ID, act, got, want, r)
				}
				if m := ts.server.nodActionMax(u, a.ID, act); m != "never" && m != "auto" {
					t.Fatalf("legacy ceiling %s:%s is %s", a.ID, act, m)
				}
			}
		}
	}
}

// The ceiling per action: saved in the new form, read back, at most ask
// clamps the person's auto, and the form before 2.02 written beside it is
// never more permissive (only "ask" becomes the person's own choice).
func TestNodRightsMaxPerAction(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	path := "/api/v1/users/" + owner.Name + "/nod/rights"
	max := map[string]string{"mail:send": "ask", "mail:delete": "never", "calendar:read": "ask", "calendar:write": "never",
		"calendar:send": "never", "calendar:delete": "never", "contacts:read": "never", "contacts:write": "never", "contacts:delete": "never",
		"docker:write": "ask", "web:read": "never"}
	if code, body := ts.nodPut(path, map[string]any{"max": max}); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, body := ts.nodPut("/api/v1/nod/rights", map[string]any{"choices": map[string]string{"mail:send": "auto", "calendar:read": "auto", "docker:write": "auto", "files:write": "auto"}}); code != 200 {
		t.Fatalf("choices: %d %s", code, body)
	}
	for key, want := range map[string]string{"mail:send": "ask", "mail:delete": "never", "mail:read": "auto", "mail:write": "ask",
		"calendar:read": "ask", "calendar:write": "never", "contacts:read": "never", "docker:write": "ask", "docker:read": "auto",
		"web:read": "never", "files:write": "auto"} {
		area, act, _ := strings.Cut(key, ":")
		if got := ts.server.nodChoice(owner, area, act); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
	}
	// Kept on the stick: read again from the file, as after a restart.
	ts.server.kyceAppSt.mu.Lock()
	ts.server.kyceAppSt.loaded = false
	ts.server.kyceAppSt.mu.Unlock()
	if m := ts.server.nodActionMax(owner, "mail", "send"); m != "ask" {
		t.Errorf("mail:send after reading the file again: %s", m)
	}
	if m := ts.server.nodActionMax(owner, "contacts", "read"); m != "never" {
		t.Errorf("contacts:read after reading the file again: %s", m)
	}
	// Read back: max and the person's own pick per action.
	res, body := ts.request("GET", path, nil)
	var view struct {
		Areas []nodAreaView `json:"areas"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &view) != nil {
		t.Fatalf("get: %d %s", res.StatusCode, body)
	}
	seen := 0
	for _, a := range view.Areas {
		for _, act := range a.Actions {
			if want, ok := max[a.ID+":"+act.ID]; ok {
				seen++
				if act.Max != want {
					t.Errorf("%s:%s max %s, want %s", a.ID, act.ID, act.Max, want)
				}
			} else if act.Max != "auto" {
				t.Errorf("%s:%s max %s, want auto (kept)", a.ID, act.ID, act.Max)
			}
		}
		if a.ID == "mail" && a.Actions[2].Pick != "auto" {
			t.Errorf("pick of mail:send lost: %+v", a.Actions[2])
		}
	}
	if seen != len(max) {
		t.Errorf("saw %d of %d ceilings", seen, len(max))
	}
	// The form before 2.02 beside it.
	r, has := ts.server.nodRightsOf(owner)
	if r.Areas["contacts"] != kyceNever || r.Areas["calendar"] != kyceRead || r.Areas["mail"] != kyceWrite || r.Areas["web"] != kyceNever || r.Areas["mail:delete"] != kyceNever {
		t.Errorf("legacy areas: %v", r.Areas)
	}
	for _, a := range nodAreas {
		for _, act := range nodAreaActions(a) {
			now, old := ts.server.nodChoice(owner, a.ID, act), legacyNodChoice(r, has, owner, a.ID, act)
			if (now == "never") != (old == "never") || max[a.ID+":"+act] != "ask" && now != old {
				t.Errorf("%s:%s now %s, an older titand %s", a.ID, act, now, old)
			}
		}
	}
	// Only some actions named: the others keep theirs.
	if code, body := ts.nodPut(path, map[string]any{"max": map[string]string{"mail:send": "auto"}}); code != 200 {
		t.Fatalf("save one: %d %s", code, body)
	}
	if m := ts.server.nodActionMax(owner, "mail", "delete"); m != "never" {
		t.Errorf("mail:delete after saving another action: %s", m)
	}
	if c := ts.server.nodChoice(owner, "mail", "send"); c != "auto" {
		t.Errorf("mail:send after raising: %s", c)
	}
	// The form before 2.02 replaces the ceilings per action.
	if code, body := ts.nodPut(path, map[string]any{"areas": map[string]string{"mail": "read"}}); code != 200 {
		t.Fatalf("legacy save: %d %s", code, body)
	}
	if m := ts.server.nodActionMax(owner, "mail", "send"); m != "never" {
		t.Errorf("legacy save kept max: %s", m)
	}
	if m := ts.server.nodActionMax(owner, "calendar", "read"); m != "auto" {
		t.Errorf("calendar:read after a legacy save: %s", m)
	}
	// Invalid levels and an administrators' area for a user are refused.
	for _, bad := range []map[string]string{{"mail:send": "write"}, {"mail:fly": "ask"}, {"nope:read": "ask"}} {
		if code, _ := ts.nodPut(path, map[string]any{"max": bad}); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	if code, _ := ts.nodPut("/api/v1/users/anna/nod/rights", map[string]any{"max": map[string]string{"docker:read": "ask"}}); code != http.StatusBadRequest {
		t.Errorf("docker for a user: %d", code)
	}
	if code, body := ts.nodPut("/api/v1/users/anna/nod/rights", map[string]any{"max": map[string]string{"files:write": "ask"}}); code != 200 {
		t.Fatalf("user save: %d %s", code, body)
	}
	anna, _ := ts.users.Get("anna")
	if r, _ := ts.server.nodRightsOf(anna); r.Max["docker:read"] != "" || r.Areas["docker"] != "" {
		t.Errorf("administrators' areas stored for a user: %+v", r)
	}
}

// The MCP layer for each level, for a reading and a changing tool, with
// the level set by the administrator's ceiling: never refuses, ask waits
// for the person with a card, auto runs.
func TestMCPNodLevels(t *testing.T) {
	ts, owner, token := mcpNodServer(t)
	path := "/api/v1/users/" + owner.Name + "/nod/rights"
	ts.nodChoices(owner, "auto")
	read := map[string]any{"from": "2026-11-01", "to": "2026-12-01"}
	event := map[string]any{"title": "Zahnarzt", "start": "2026-11-13T09:00", "calendar": "Termine"}
	for _, level := range []string{"never", "ask", "auto"} {
		if code, body := ts.nodPut(path, map[string]any{"max": map[string]string{"calendar:read": level, "calendar:write": level}}); code != 200 {
			t.Fatalf("%s: %d %s", level, code, body)
		}
		for _, call := range []struct {
			tool string
			args map[string]any
		}{{"calendar_search", read}, {"calendar_create", event}} {
			if level == "never" {
				// Not offered and refused.
				if slices.Contains(mcpToolNames(t, ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil))), call.tool) {
					t.Errorf("%s listed at never", call.tool)
				}
				if reply := ts.mcp(token, "2025-06-18", rpc(7, "tools/call", map[string]any{"name": call.tool, "arguments": call.args})); reply.msg["error"] == nil {
					t.Errorf("%s at never ran: %s", call.tool, reply.body)
				}
				continue
			}
			text, isErr, _ := ts.mcpCall(token, call.tool, call.args)
			switch level {
			case "ask":
				if isErr || !strings.HasPrefix(text, "Wartet auf Bestätigung") {
					t.Errorf("%s at ask: %v %q", call.tool, isErr, text)
					continue
				}
				ts.decide(ts.openApproval(call.tool), false)
			case "auto":
				if isErr || strings.Contains(text, "Wartet") {
					t.Errorf("%s at auto: %v %q", call.tool, isErr, text)
				}
			}
		}
	}
	// The person's never for reading stops the other actions too.
	if code, body := ts.nodPut("/api/v1/nod/rights", map[string]any{"choices": map[string]string{"calendar:read": "never", "calendar:write": "auto"}}); code != 200 {
		t.Fatalf("choices: %d %s", code, body)
	}
	if reply := ts.mcp(token, "2025-06-18", rpc(7, "tools/call", map[string]any{"name": "calendar_create", "arguments": event})); reply.msg["error"] == nil {
		t.Errorf("create with reading at never ran: %s", reply.body)
	}
}
