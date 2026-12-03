package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/tmail"
	"github.com/ra5on/TitanOS/backend/internal/tmail/tmailtest"
)

const immoMail = "From: \"ImmoScout24\" <info@immobilienscout24.de>\r\nTo: alice@example.org\r\nSubject: Neue Angebote\r\nMessage-ID: <immo-%d@example.net>\r\n" +
	"Date: Wed, 02 Dec 2026 09:00:00 +0100\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nNeue Wohnungen.\r\n"

// 1.80 (owner 03.12.2026: "er sollte alle E-Mails von ImmoScout24 löschen,
// aber der hat gar nichts gemacht"): the search covers every mailbox and
// names each mail's account and folder; a delete or move whose mails are
// not in the folder it names is refused (no "done", and never mails of the
// trash with the same numbers); "deleted" counts what was deleted.
func TestAgentMailDeleteOnlyWhereTheMailsAre(t *testing.T) {
	e := newAgentMailEnv(t)
	e.srv.Deliver("INBOX", strings.Replace(immoMail, "%d", "1", 1))
	e.srv.Deliver("INBOX", strings.Replace(immoMail, "%d", "2", 1))
	// A mail in the trash whose number may equal an inbox mail's.
	e.srv.Deliver("Trash", strings.Replace(immoMail, "%d", "3", 1))
	// A second mailbox of the person (on the same test server: the same
	// mails a second time under another account).
	input := mailInput(e.srv, tmailtest.Password)
	input["name"] = "Zweites"
	res, body := e.ts.do(e.ts.client, "POST", "/api/v1/mail/accounts", input)
	if res.StatusCode != 201 {
		t.Fatalf("second mailbox: %d %s", res.StatusCode, body)
	}
	var secondBox tmail.MailboxView
	json.Unmarshal(body, &secondBox)

	all := e.box(t, agent.Policy{Preset: agent.PresetAll})
	chat := &agent.Chat{Entries: []agent.Entry{{Role: "user", Content: "Lösch alle Mails von ImmoScout24"}}}
	_, out := mailRun(t, all, chat, "mail_search", `{"from":"ImmoScout24"}`)
	var found struct {
		Mails []agentMailRow
		Total int
	}
	if err := json.Unmarshal([]byte(out.Text), &found); err != nil {
		t.Fatalf("search: %v %s", err, out.Text)
	}
	byPlace := map[string][]uint32{}
	for _, m := range found.Mails {
		byPlace[m.Account+"|"+m.Folder] = append(byPlace[m.Account+"|"+m.Folder], m.UID)
	}
	if len(found.Mails) != 6 || len(byPlace[e.id+"|INBOX"]) != 2 || len(byPlace[e.id+"|Trash"]) != 1 || len(byPlace[secondBox.ID+"|INBOX"]) != 2 || secondBox.ID == e.id {
		t.Fatalf("search over both mailboxes: %s", out.Text)
	}
	inbox := byPlace[e.id+"|INBOX"]
	uids, _ := json.Marshal(inbox)
	// The mistake of the owner's chat: inbox mails named with the trash.
	if _, err := all.Prepare(context.Background(), chat, "mail_delete", json.RawMessage(`{"account":"`+e.id+`","folder":"Trash","uids":`+string(uids)+`}`)); err == nil || !strings.Contains(err.Error(), "not in the folder") {
		t.Fatalf("delete in the wrong folder: %v", err)
	}
	if _, err := all.Prepare(context.Background(), chat, "mail_move", json.RawMessage(`{"account":"`+e.id+`","folder":"Trash","uids":`+string(uids)+`,"to":"INBOX"}`)); err == nil {
		t.Fatal("move from the wrong folder")
	}
	if e.srv.Count("Trash") != 1 || e.srv.Count("INBOX") != 3 {
		t.Fatalf("something changed: trash %d inbox %d", e.srv.Count("Trash"), e.srv.Count("INBOX"))
	}
	// Right: per account and folder; the count is what was deleted.
	_, out = mailRun(t, all, chat, "mail_delete", `{"account":"`+e.id+`","folder":"INBOX","uids":`+string(uids)+`}`)
	if !strings.Contains(out.Text, `"deleted":2`) || e.srv.Count("INBOX") != 1 || e.srv.Count("Trash") != 3 {
		t.Fatalf("delete: %s inbox %d trash %d", out.Text, e.srv.Count("INBOX"), e.srv.Count("Trash"))
	}
	// Approved, but the mails went meanwhile: no "done".
	rest := byPlace[e.id+"|Trash"]
	p := pimPrepare(t, all, chat, "mail_delete", `{"account":"`+e.id+`","folder":"Trash","uids":[`+jsonNum(rest[0])+`]}`)
	if err := e.m.Delete(context.Background(), "alex", e.id, "Trash", rest); err != nil {
		t.Fatal(err)
	}
	if _, err := all.Execute(context.Background(), chat, p); err == nil || !strings.Contains(err.Error(), "nothing was deleted") {
		t.Fatalf("gone meanwhile: %v", err)
	}
}
