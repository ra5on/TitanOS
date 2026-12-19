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

// 2.03: one set of rights per account. Saved in the new form it applies
// exactly; Max and Person hold the same set and the form before 2.02 is
// written beside it, so 2.02 and 1.98–2.01 allow nothing more. Rights saved
// before (ceiling and choice) apply as the stricter of both, also for the
// actions a later save does not name. The person cannot set them.
func TestNodRightsSingleSet(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	path := "/api/v1/users/" + owner.Name + "/nod/rights"
	order := map[string]int{"never": 0, "ask": 1, "auto": 2}
	// As 2.02 left it: the ceiling ask for mail:send, the person never for
	// contacts:write and auto for calendar:write (ceiling never).
	ts.setNodRights(owner, kyceAccountRights{Max: map[string]string{"mail:send": "ask", "calendar:write": "never"},
		Person: map[string]string{"mail:send": "auto", "contacts:write": "never", "calendar:write": "auto", "files:write": "auto"}})
	before := map[string]string{}
	for _, a := range nodAreas {
		for _, act := range nodAreaActions(a) {
			before[a.ID+":"+act] = ts.server.nodChoice(owner, a.ID, act)
		}
	}
	if before["mail:send"] != "ask" || before["contacts:write"] != "never" || before["calendar:write"] != "never" || before["files:write"] != "auto" || before["mail:write"] != "ask" {
		t.Fatalf("stricter of both: %v", before)
	}
	// One action saved: every other one keeps what applied (no gain).
	if code, body := ts.nodPut(path, map[string]any{"rights": map[string]string{"web:read": "ask"}}); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	for key, want := range before {
		if key == "web:read" {
			want = "ask"
		}
		area, act, _ := strings.Cut(key, ":")
		if got := ts.server.nodChoice(owner, area, act); got != want {
			t.Errorf("%s after saving another action: %s, want %s", key, got, want)
		}
	}
	rights := map[string]string{"mail:read": "auto", "mail:write": "never", "mail:send": "ask", "mail:delete": "never", "calendar:read": "ask",
		"calendar:write": "auto", "contacts:read": "never", "contacts:write": "auto", "docker:write": "ask", "web:read": "never", "files:write": "auto"}
	if code, body := ts.nodPut(path, map[string]any{"rights": rights}); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	// Kept on the stick: read again from the file, as after a restart.
	ts.server.kyceAppSt.mu.Lock()
	ts.server.kyceAppSt.loaded = false
	ts.server.kyceAppSt.mu.Unlock()
	r, has := ts.server.nodRightsOf(owner)
	for key, want := range rights {
		area, act, _ := strings.Cut(key, ":")
		if key == "contacts:write" {
			want = "never" // reading at never stops the rest of the area
		}
		if got := ts.server.nodChoice(owner, area, act); got != want {
			t.Errorf("%s: %s, want %s", key, got, want)
		}
		if r.Max[key] != rights[key] || r.Person[key] != rights[key] {
			t.Errorf("%s stored as max %q, person %q", key, r.Max[key], r.Person[key])
		}
	}
	// No older version allows more: 2.02 takes the lower of Max and Person
	// (both the set), 1.98–2.01 the choice under the ceiling per area.
	for _, a := range nodAreas {
		for _, act := range nodAreaActions(a) {
			now := ts.server.nodChoice(owner, a.ID, act)
			if old := legacyNodChoice(r, has, owner, a.ID, act); order[old] > order[now] {
				t.Errorf("%s:%s now %s, an older titand %s", a.ID, act, now, old)
			}
		}
	}
	// The view: choice is what applies; GET for the person, PUT refused.
	res, body := ts.request("GET", "/api/v1/nod/rights", nil)
	var view struct {
		Areas []nodAreaView `json:"areas"`
		Admin bool          `json:"admin"`
	}
	if res.StatusCode != 200 || json.Unmarshal(body, &view) != nil || !view.Admin {
		t.Fatalf("get: %d %s", res.StatusCode, body)
	}
	for _, a := range view.Areas {
		for _, act := range a.Actions {
			if act.Choice != ts.server.nodChoice(owner, a.ID, act.ID) {
				t.Errorf("view %s:%s %s", a.ID, act.ID, act.Choice)
			}
		}
	}
	if code, _ := ts.nodPut("/api/v1/nod/rights", map[string]any{"choices": map[string]string{"mail:send": "auto"}}); code != http.StatusForbidden {
		t.Errorf("person's own PUT: %d", code)
	}
	// The form of 2.02 ({max}) means the same set.
	if code, body := ts.nodPut(path, map[string]any{"max": map[string]string{"mail:send": "auto"}}); code != 200 {
		t.Fatalf("save max: %d %s", code, body)
	}
	if c := ts.server.nodChoice(owner, "mail", "send"); c != "auto" {
		t.Errorf("mail:send after max: %s", c)
	}
	// Invalid levels and an administrators' area for a user are refused.
	for _, bad := range []map[string]string{{"mail:send": "write"}, {"mail:fly": "ask"}, {"nope:read": "ask"}} {
		if code, _ := ts.nodPut(path, map[string]any{"rights": bad}); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if res, body := ts.request("POST", "/api/v1/users", map[string]any{"name": "anna", "password": testPassword, "role": "user"}); res.StatusCode != http.StatusCreated {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
	if code, _ := ts.nodPut("/api/v1/users/anna/nod/rights", map[string]any{"rights": map[string]string{"docker:read": "ask"}}); code != http.StatusBadRequest {
		t.Errorf("docker for a user: %d", code)
	}
	if code, body := ts.nodPut("/api/v1/users/anna/nod/rights", map[string]any{"rights": map[string]string{"files:write": "ask"}}); code != 200 {
		t.Fatalf("user save: %d %s", code, body)
	}
	anna, _ := ts.users.Get("anna")
	if r, _ := ts.server.nodRightsOf(anna); r.Max["docker:read"] != "" || r.Areas["docker"] != "" || r.Person["docker:read"] != "" {
		t.Errorf("administrators' areas stored for a user: %+v", r)
	}
	// The form before 2.02 still sets ceilings.
	if code, body := ts.nodPut(path, map[string]any{"areas": map[string]string{"mail": "read"}}); code != 200 {
		t.Fatalf("legacy save: %d %s", code, body)
	}
	if c := ts.server.nodChoice(owner, "mail", "send"); c != "never" {
		t.Errorf("legacy save: %s", c)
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
				// 2.03: still listed, refused with the cause.
				if !slices.Contains(mcpToolNames(t, ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil))), call.tool) {
					t.Errorf("%s not listed at never", call.tool)
				}
				if text, isErr, _ := ts.mcpCall(token, call.tool, call.args); !isErr || !strings.Contains(text, "„Nie“") {
					t.Errorf("%s at never: %v %q", call.tool, isErr, text)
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
				ts.mcpCall(token, call.tool, call.args) // hears the refusal
			case "auto":
				if isErr || strings.Contains(text, "Wartet") {
					t.Errorf("%s at auto: %v %q", call.tool, isErr, text)
				}
			}
		}
	}
	// Never for reading stops the other actions of the area too.
	if code, body := ts.nodPut(path, map[string]any{"rights": map[string]string{"calendar:read": "never", "calendar:write": "auto"}}); code != 200 {
		t.Fatalf("rights: %d %s", code, body)
	}
	if text, isErr, _ := ts.mcpCall(token, "calendar_create", event); !isErr {
		t.Errorf("create with reading at never ran: %s", text)
	}
}
