package api

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
	"github.com/ra5on/TitanOS/backend/internal/tlscert"
)

func TestMCPPIMScope(t *testing.T) {
	for act, want := range map[string]string{kyceActRead: "pim:read", kyceActWrite: "pim:write", kyceActSend: "pim:write", kyceActDelete: "pim:write"} {
		if got := mcpPIMScope(act); got != want {
			t.Errorf("%s: %s, want %s", act, got, want)
		}
	}
	for name, meta := range mcpPIM {
		if !kyceLayerTools[name] {
			t.Errorf("%s is not part of the Kyce interface v1", name)
		}
		if !slices.Contains([]string{"mail", "calendar", "contacts", "reminders", "notes"}, meta[0]) {
			t.Errorf("%s: area %s", name, meta[0])
		}
	}
	if !slices.Contains(auth.TokenScopes, "pim:read") || !slices.Contains(auth.TokenScopes, "pim:write") || auth.AdminScope("pim:write") {
		t.Fatal("pim scopes missing or admin only")
	}
}

// mcpPIMServer is a server with a calendar holding "Zahnarzt", a contact
// and the MCP server on.
func mcpPIMServer(t *testing.T) (*testServer, auth.User) {
	t.Helper()
	ts := newTestServer(t)
	ts.setup()
	ts.withShare()
	pim, _, _ := pimTestStore(t)
	ts.server.opts.PIM = pim
	owner, _ := ts.server.opts.Users.Get("alex")
	if _, err := pim.CreateCollection(store.Calendar, owner.Name, "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Calendar, owner.Name, "termine", "termin.ics", pimEvent("Zahnarzt"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Contacts, owner.Name, store.DefaultBook, "kim.vcf", pimCard("Kim"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	ts.mcpOn()
	return ts, owner
}

// The tools of the layer that MCP offers are decided in mcpPIM, with the
// area and kind of action the rights of Kyce give them.
func TestMCPPIMToolsDecided(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	layer := ts.server.mcpPIMLayer(owner)
	if len(layer) == 0 {
		t.Fatal("no PIM tools")
	}
	for _, tool := range ts.server.personalModelTools(owner) {
		area := kyceAreaOfCap(tool.Cap)
		if !kyceLayerTools[tool.Name] || !slices.Contains([]string{"mail", "calendar", "contacts", "reminders", "notes"}, area) {
			continue
		}
		meta, ok := mcpPIM[tool.Name]
		if !ok {
			t.Errorf("%s (%s) not decided for MCP", tool.Name, area)
			continue
		}
		if meta[0] != area || meta[1] != kyceToolAction(tool) {
			t.Errorf("%s: %v, layer says %s/%s", tool.Name, meta, area, kyceToolAction(tool))
		}
	}
	for _, tool := range layer {
		if tool.Change && (tool.plan == nil || tool.do == nil) || !tool.Change && tool.read == nil {
			t.Errorf("%s cannot run", tool.Name)
		}
	}
}

// pim:read gives the reading tools, pim:write the changes; every tool of
// the list carries its area and kind of action in _meta and fitting
// annotations.
func TestMCPPIMListAndMeta(t *testing.T) {
	ts, _ := mcpPIMServer(t)
	none := ts.mcpToken("alex", "mcp", "system:read")
	if names := mcpToolNames(t, ts.mcp(none, "2025-06-18", rpc(1, "tools/list", nil))); slices.Contains(names, "calendar_search") {
		t.Fatalf("PIM without scope: %v", names)
	}
	reader := ts.mcpToken("alex", "mcp", "pim:read")
	names := mcpToolNames(t, ts.mcp(reader, "2025-06-18", rpc(1, "tools/list", nil)))
	if !slices.Contains(names, "calendar_search") || !slices.Contains(names, "contacts_search") || !slices.Contains(names, "tasks_list") || slices.Contains(names, "calendar_create") {
		t.Fatalf("pim:read: %v", names)
	}
	writer := ts.mcpToken("alex", "mcp", "pim:read", "pim:write", "system:read", "files:read")
	reply := ts.mcp(writer, "2025-06-18", rpc(1, "tools/list", nil))
	names = mcpToolNames(t, reply)
	for _, want := range []string{"calendar_create", "calendar_delete", "contacts_create", "tasks_create", "tasks_delete", "system_status"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s missing with pim:write", want)
		}
	}
	areas := []string{"mail", "calendar", "contacts", "reminders", "notes", "home", "web", "server"}
	acts := []string{"read", "write", "send", "delete"}
	for _, v := range reply.msg["result"].(map[string]any)["tools"].([]any) {
		tool := v.(map[string]any)
		name := tool["name"].(string)
		meta, ok := tool["_meta"].(map[string]any)
		if !ok || !slices.Contains(areas, meta["titanos/area"].(string)) || !slices.Contains(acts, meta["titanos/act"].(string)) {
			t.Errorf("%s: _meta %v", name, tool["_meta"])
			continue
		}
		notes := tool["annotations"].(map[string]any)
		if (meta["titanos/act"] == "read") != (notes["readOnlyHint"] == true) {
			t.Errorf("%s: act %v, readOnlyHint %v", name, meta["titanos/act"], notes["readOnlyHint"])
		}
		if p, ok := mcpPIM[name]; ok {
			if meta["titanos/area"] != p[0] || meta["titanos/act"] != p[1] || (p[1] == "delete") != (notes["destructiveHint"] == true) {
				t.Errorf("%s: _meta %v, annotations %v", name, meta, notes)
			}
		} else if meta["titanos/area"] != "server" && meta["titanos/area"] != "home" {
			t.Errorf("%s: area %v", name, meta["titanos/area"])
		}
	}
}

// The rights of Kyce apply: the ceiling read refuses changes, never
// refuses, ask needs confirm=true, auto runs; a delete keeps a copy in the
// trash.
func TestMCPPIMRights(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	token := ts.mcpToken("alex", "mcp", "pim:read", "pim:write")
	person := func(choices map[string]string) {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"choices": choices})
		req, _ := http.NewRequest("PUT", ts.url+"/api/v1/kyce-app/mine", bytes.NewReader(data))
		req.Header.Set("Origin", ts.url)
		res, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("choices: %d %s", res.StatusCode, body)
		}
	}

	// Reading runs at the defaults.
	if text, isErr, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01"}); isErr || !strings.Contains(text, "Zahnarzt") {
		t.Fatalf("search: %s", text)
	}
	// The ceiling read of the administrator: no change.
	event := map[string]any{"title": "Friseur", "start": "2026-11-12T10:00", "calendar": "Termine"}
	if text, isErr, _ := ts.mcpCall(token, "calendar_create", event); !isErr || !strings.Contains(text, "Einstellungen › Kyce") {
		t.Fatalf("created at ceiling read: %s", text)
	}
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"areas": map[string]string{"calendar": "write", "contacts": "write"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	// Write at auto runs without confirm, with the full schema of the
	// toolbox (alarms).
	event["alarms"] = []int{15}
	if text, isErr, _ := ts.mcpCall(token, "calendar_create", event); isErr {
		t.Fatalf("create: %s", text)
	}
	if text, _, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01", "query": "Friseur"}); !strings.Contains(text, "Friseur") {
		t.Fatalf("created event not found: %s", text)
	}
	// Delete is ask by default: without confirm refused with the plan.
	del := map[string]any{"id": "cal:termine/termin.ics"}
	text, isErr, _ := ts.mcpCall(token, "calendar_delete", del)
	if !isErr || !strings.Contains(text, "confirm=true") || !strings.Contains(text, "Zahnarzt") {
		t.Fatalf("delete without confirm: %s", text)
	}
	if _, err := ts.server.opts.PIM.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err != nil {
		t.Fatalf("deleted without confirm: %v", err)
	}
	del["confirm"] = true
	if text, isErr, _ := ts.mcpCall(token, "calendar_delete", del); isErr {
		t.Fatalf("delete with confirm: %s", text)
	}
	if _, err := ts.server.opts.PIM.Get(store.Calendar, owner.Name, "termine", "termin.ics"); err == nil {
		t.Fatal("still there")
	}
	var trash struct {
		Trash []kyceTrashEntry `json:"trash"`
	}
	if res, b := ts.request("GET", "/api/v1/kyce-app/trash", nil); res.StatusCode != 200 || json.Unmarshal(b, &trash) != nil || len(trash.Trash) != 1 || trash.Trash[0].Tool != "calendar_delete" {
		t.Fatalf("trash: %d %s", res.StatusCode, b)
	}
	// The person chooses never for deleting contacts and ask for writing.
	person(map[string]string{"contacts:delete": "never", "contacts:write": "ask"})
	if text, isErr, _ := ts.mcpCall(token, "contacts_delete", map[string]any{"id": "card:" + store.DefaultBook + "/kim.vcf", "confirm": true}); !isErr || !strings.Contains(text, "never") {
		t.Fatalf("delete at never: %s", text)
	}
	if text, isErr, _ := ts.mcpCall(token, "contacts_create", map[string]any{"first": "Lu"}); !isErr || !strings.Contains(text, "confirm=true") {
		t.Fatalf("create at ask without confirm: %s", text)
	}
	if text, isErr, _ := ts.mcpCall(token, "contacts_create", map[string]any{"first": "Lu", "confirm": true}); isErr {
		t.Fatalf("create at ask with confirm: %s", text)
	}
	// Never for reading the calendar takes the whole area.
	person(map[string]string{"calendar:read": "never"})
	if text, isErr, _ := ts.mcpCall(token, "calendar_search", map[string]any{}); !isErr || !strings.Contains(text, "never") {
		t.Fatalf("search at never: %s", text)
	}
}

// The MCP page shows the pin of the certificate, to every account, and the
// PIM tools with their scopes to administrators.
func TestMCPSettingsSPKIAndPIM(t *testing.T) {
	ts := newTestServerWith(t, func(o *Options) {
		m, err := tlscert.NewManager(o.Store, "nas")
		if err != nil {
			t.Fatal(err)
		}
		o.Certificate = m
	})
	ts.setup()
	cert, err := ts.server.opts.Certificate.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatal(err)
	}
	want := spkiOf(cert)
	if want == "" {
		t.Fatal("no pin")
	}
	var view struct {
		SPKI  string        `json:"spki"`
		Tools []mcpToolView `json:"tools"`
	}
	res, body := ts.request("GET", "/api/v1/system/mcp", nil)
	if res.StatusCode != 200 || json.Unmarshal(body, &view) != nil || view.SPKI != want {
		t.Fatalf("spki: %d %s (want %s)", res.StatusCode, body, want)
	}
	found := map[string]mcpToolView{}
	for _, tool := range view.Tools {
		found[tool.Name] = tool
	}
	// No mailbox of the administrator: mail_send is listed anyway.
	if v, ok := found["mail_send"]; !ok || v.Scope != "pim:write" || v.Area != "mail" || v.Kind != "change" || v.Dangerous {
		t.Fatalf("mail_send: %+v", v)
	}
	if v, ok := found["notes_search"]; !ok || v.Scope != "pim:read" || v.Kind != "read" {
		t.Fatalf("notes_search: %+v", v)
	}
	// A user sees the pin, not the tools.
	if _, err := ts.users.Create("gast", testPassword, auth.RoleUser); err != nil {
		t.Fatal(err)
	}
	gast := ts.newClient()
	ts.do(gast, "POST", "/api/v1/login", credentials{Name: "gast", Password: testPassword})
	res, body = ts.do(gast, "GET", "/api/v1/system/mcp", nil)
	view.SPKI, view.Tools = "", nil
	if res.StatusCode != 200 || json.Unmarshal(body, &view) != nil || view.SPKI != want || len(view.Tools) != 0 {
		t.Fatalf("user: %d %s", res.StatusCode, body)
	}
}

// Kyce switched off for the account by an administrator: no PIM tool over
// MCP, with a reason of its own; on again, they work.
func TestMCPPIMKyceOff(t *testing.T) {
	ts, owner := mcpPIMServer(t)
	token := ts.mcpToken("alex", "mcp", "pim:read", "pim:write")
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"off": true}); res.StatusCode != 200 {
		t.Fatalf("off: %d %s", res.StatusCode, b)
	}
	if text, isErr, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01"}); !isErr || !strings.Contains(text, "switched Kyce off") {
		t.Fatalf("search while off: %s", text)
	}
	if text, isErr, _ := ts.mcpCall(token, "contacts_create", map[string]any{"first": "Lu", "confirm": true}); !isErr || !strings.Contains(text, "switched Kyce off") {
		t.Fatalf("create while off: %s", text)
	}
	ts.request("PUT", "/api/v1/kyce-app/accounts/"+owner.Name, map[string]any{"off": false})
	if text, isErr, _ := ts.mcpCall(token, "calendar_search", map[string]any{"from": "2026-11-01", "to": "2026-12-01"}); isErr || !strings.Contains(text, "Zahnarzt") {
		t.Fatalf("search after on: %s", text)
	}
}

// A mail whose acceptance is unknown: the tools say not to send it again,
// so that a client does not repeat the call.
func TestMCPMailSendUnconfirmed(t *testing.T) {
	ts, srv, _ := newMailServer(t)
	pim, _, _ := pimTestStore(t)
	ts.server.opts.PIM = pim
	if _, err := pim.CreateCollection(store.Calendar, "alex", "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pim.Put(store.Calendar, "alex", "termine", "termin.ics", pimEvent("Zahnarzt"), store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	ts.mcpOn()
	ts.grantMail("alex")
	id := ts.addMailbox(ts.client, srv)
	if res, b := ts.request("PUT", "/api/v1/kyce-app/accounts/alex", map[string]any{"areas": map[string]string{"mail": "write", "calendar": "write"}}); res.StatusCode != 200 {
		t.Fatalf("ceiling: %d %s", res.StatusCode, b)
	}
	token := ts.mcpToken("alex", "mcp", "pim:read", "pim:write")
	srv.LoseDataReply.Store(true)
	for name, args := range map[string]map[string]any{
		"mail_send":       {"to": []string{"bob@example.net"}, "subject": "Angebot", "text": "x", "confirm": true},
		"calendar_invite": {"account": id, "to": "bob@example.net", "collection": "termine", "object": "termin.ics", "confirm": true},
	} {
		text, isErr, _ := ts.mcpCall(token, name, args)
		if !isErr || !strings.Contains(text, "mail_send_unconfirmed") || !strings.Contains(text, "Do not send it again") {
			t.Errorf("%s: %s", name, text)
		}
	}
	if len(srv.Sent()) != 2 {
		t.Fatalf("sent: %d", len(srv.Sent()))
	}
}
