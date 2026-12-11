package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/nod"
	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

// mcpNodMailServer is mcpNodServer with T-Mail and a mailbox with two mails
// (2.03: "E-Mails abrufen ging nicht nur mit Lesen").
func mcpNodMailServer(t *testing.T) (*testServer, auth.User, string) {
	t.Helper()
	ts, srv, _ := newMailServer(t)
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
	ts.grantMail("alex")
	ts.addMailbox(ts.client, srv)
	for i, subject := range []string{"Rechnung Dezember", "Treffen am Freitag"} {
		srv.Deliver("INBOX", "From: Kim <kim@example.org>\r\nTo: "+"alex@example.org"+"\r\nSubject: "+subject+"\r\nDate: "+time.Now().Add(-time.Duration(i)*time.Hour).Format(time.RFC1123Z)+"\r\nMessage-ID: <m"+string(rune('a'+i))+"@example.org>\r\n\r\nHallo, hier der Text "+subject+".\r\n")
	}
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

// 2.03 ("E-Mails abrufen ging nicht nur mit Lesen, ich musste alles auf
// Automatisch stellen"): every tool of the Nod of an owner with Mail, with
// its area and kind of action; reading at auto and everything else at
// never: no reading tool is refused or asks (the internet and measurements
// stay out), every other tool refuses with the cause and runs nothing.
func TestMCPNodEveryToolReadOnly(t *testing.T) {
	ts, owner, token := mcpNodMailServer(t)
	rights := map[string]string{}
	for _, a := range nodAreas {
		for _, act := range nodAreaActions(a) {
			rights[a.ID+":"+act] = "never"
			if act == kyceActRead {
				rights[a.ID+":"+act] = "auto"
			}
		}
	}
	if code, body := ts.nodPut("/api/v1/users/"+owner.Name+"/nod/rights", map[string]any{"rights": rights}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	list := ts.mcp(token, "2025-06-18", rpc(1, "tools/list", nil))
	tools := list.msg["result"].(map[string]any)["tools"].([]any)
	mail := 0
	for _, v := range tools {
		tool := v.(map[string]any)
		name := tool["name"].(string)
		if name == "pending_result" {
			continue
		}
		meta := tool["_meta"].(map[string]any)
		act := meta["titanos/act"].(string)
		d := tool["description"].(string)
		args := exampleArgs(d)
		t.Logf("%-22s %-9s %-7s", name, meta["titanos/area"], act)
		if strings.HasPrefix(name, "mail_") {
			mail++
		}
		if name == "mail_summarize" {
			t.Errorf("mail_summarize offered to Nod (needs Kyce's local model)")
		}
		if act == kyceActRead && slices.Contains([]string{"ping", "speedtest", "web_search", "web_read", "web_research", "weather", "football"}, name) {
			continue
		}
		text, isErr, _ := ts.mcpCall(token, name, args)
		if act != kyceActRead {
			if !isErr || !strings.Contains(text, "„Nie“") {
				t.Errorf("%s (%s) at never: %v %.200q", name, act, isErr, text)
			}
			continue
		}
		if strings.Contains(text, "Wartet auf Bestätigung") || strings.Contains(text, "„Nie“") {
			t.Errorf("%s: reading refused or asked: %.200q", name, text)
		}
		if isErr && !strings.HasPrefix(text, "Fehler") {
			t.Errorf("%s: unclear error %.200q", name, text)
		}
	}
	if mail < 8 {
		t.Errorf("only %d mail tools", mail)
	}
	// Fetching mail as a model does: folders, list, read, search, digest.
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"mail_folders", map[string]any{}, "INBOX"},
		{"mail_list", map[string]any{"folder": "INBOX", "unread": true}, "Rechnung Dezember"},
		{"mail_read", map[string]any{"folder": "INBOX", "uid": 1}, "hier der Text"},
		{"mail_search", map[string]any{"query": "Freitag"}, "Treffen am Freitag"},
		{"mail_digest", map[string]any{"since": "7d"}, "kim@example.org"},
	} {
		text, isErr, _ := ts.mcpCall(token, c.name, c.args)
		if isErr || !strings.Contains(text, c.want) {
			t.Errorf("%s: %v %.300q", c.name, isErr, text)
		}
	}
	// Reading leaves the mail unread for the person.
	if text, _, _ := ts.mcpCall(token, "mail_list", map[string]any{"folder": "INBOX", "unread": true}); !strings.Contains(text, "Rechnung Dezember") {
		t.Errorf("mail_read marked the mail as read: %.300q", text)
	}
}

// 2.03: reading at ask, end to end on the MCP layer: the card appears, the
// person confirms, TitanOS reads itself; the model's next call with other
// field order, spaces and default values gets the result; pending_result
// hands out what was decided after the call stopped waiting.
func TestMCPNodAskReadAndRepeat(t *testing.T) {
	ts, owner, token := mcpNodMailServer(t)
	if code, body := ts.nodPut("/api/v1/users/"+owner.Name+"/nod/rights", map[string]any{"rights": map[string]string{"mail:read": "ask"}}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	text, isErr, _ := ts.mcpCall(token, "mail_list", map[string]any{"folder": "INBOX", "unread": true})
	if isErr || !strings.HasPrefix(text, "Wartet auf Bestätigung") || !strings.Contains(text, "Call this tool again with the same arguments") {
		t.Fatalf("ask: %v %q", isErr, text)
	}
	// Repeated before the decision, slightly different: the same card.
	if text, _, _ := ts.mcpCall(token, "mail_list", map[string]any{"unread": true, "folder": " INBOX", "before": nil, "account": ""}); !strings.HasPrefix(text, "Wartet") {
		t.Fatalf("repeat: %q", text)
	}
	res, body := ts.request("GET", "/api/v1/kyce-app/approvals", nil)
	if res.StatusCode != 200 || strings.Count(string(body), `"tool":"mail_list"`) != 1 {
		t.Fatalf("one card expected: %s", body)
	}
	id := ts.openApproval("mail_list")
	ts.decide(id, true)
	ts.nodRan(id)
	text, isErr, _ = ts.mcpCall(token, "mail_list", map[string]any{"folder": "INBOX", "unread": true, "limit": nil})
	if isErr || !strings.Contains(text, "Rechnung Dezember") {
		t.Fatalf("after the approval: %v %q", isErr, text)
	}
	// Used once: the next call asks again.
	if text, _, _ := ts.mcpCall(token, "mail_list", map[string]any{"folder": "INBOX", "unread": true}); !strings.HasPrefix(text, "Wartet") {
		t.Fatalf("approval used twice: %q", text)
	}
	id = ts.openApproval("mail_list")
	ts.decide(id, true)
	ts.nodRan(id)
	// Collected with pending_result instead.
	text, isErr, _ = ts.mcpCall(token, "pending_result", map[string]any{})
	if isErr || !strings.Contains(text, "mail_list") || !strings.Contains(text, "Rechnung Dezember") {
		t.Fatalf("pending_result: %v %q", isErr, text)
	}
	if text, _, _ := ts.mcpCall(token, "pending_result", map[string]any{}); !strings.Contains(text, "Keine") {
		t.Fatalf("pending_result twice: %q", text)
	}
	// While the call still waits, the approval answers it at once.
	nodApprovalWait = 5 * time.Second
	done := make(chan string, 1)
	go func() {
		text, _, _ := ts.mcpCall(token, "mail_search", map[string]any{"query": "Freitag"})
		done <- text
	}()
	var waiting string
	for i := 0; i < 200 && waiting == ""; i++ {
		time.Sleep(20 * time.Millisecond)
		st := &ts.server.kyceAppSt
		st.mu.Lock()
		for k, a := range st.approvals {
			if a.Tool == "mail_search" && a.State == "pending" {
				waiting = k
			}
		}
		st.mu.Unlock()
	}
	if waiting == "" {
		t.Fatal("no card for mail_search")
	}
	start := time.Now()
	ts.decide(waiting, true)
	select {
	case text := <-done:
		if !strings.Contains(text, "Treffen am Freitag") {
			t.Fatalf("waiting call: %q", text)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("waiting call not answered")
	}
	t.Logf("waiting call answered %v after the approval", time.Since(start))
	// Rights lowered to never after asking: the approval runs nothing.
	nodApprovalWait = 50 * time.Millisecond
	if text, _, _ := ts.mcpCall(token, "mail_read", map[string]any{"folder": "INBOX", "uid": 2}); !strings.HasPrefix(text, "Wartet") {
		t.Fatalf("read at ask: %q", text)
	}
	id = ts.openApproval("mail_read")
	if code, body := ts.nodPut("/api/v1/users/"+owner.Name+"/nod/rights", map[string]any{"rights": map[string]string{"mail:read": "never"}}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	ts.decide(id, true)
	ts.nodRan(id)
	if text, _, _ := ts.mcpCall(token, "pending_result", map[string]any{}); !strings.Contains(text, "„Nie“") || strings.Contains(text, "hier der Text") {
		t.Fatalf("ran after the rights went to never: %q", text)
	}
}
