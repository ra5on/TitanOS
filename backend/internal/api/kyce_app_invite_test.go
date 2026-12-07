package api

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ra5on/TitanOS/backend/internal/pim/store"
)

func TestKyceCalendarInvite(t *testing.T) {
	ts, provider, _ := newMailServer(t)
	s := ts.server
	pim, _, _ := pimTestStore(t)
	s.opts.PIM = pim
	s.opts.PersonalDataDir = t.TempDir()
	s.initPersonalTools()
	ts.grantMail("alex")
	box := ts.addMailbox(ts.client, provider)
	owner, _ := ts.users.Get("alex")
	if _, err := pim.CreateCollection(store.Calendar, owner.Name, "termine", store.Meta{Name: "Termine"}); err != nil {
		t.Fatal(err)
	}
	data := bytes.Replace(pimEvent("Übergabe"), []byte("END:VEVENT"), []byte("ORGANIZER:mailto:alice@example.org\r\nEND:VEVENT"), 1)
	if _, err := pim.Put(store.Calendar, owner.Name, "termine", "termin.ics", data, store.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	tool, ok := s.personalModelTool(owner, "calendar_invite")
	if !ok || kyceAreaOfCap(tool.Cap) != "calendar" {
		t.Fatal("no calendar_invite", ok)
	}
	args, _ := json.Marshal(map[string]string{"account": box, "to": "gast@example.test", "collection": "termine", "object": "termin.ics"})
	ctx := context.Background()
	planned, err := tool.plan(ctx, owner, "", args)
	if err != nil || !strings.Contains(planned.Summary, "gast@example.test") || !strings.Contains(planned.Summary, "Übergabe") {
		t.Fatalf("plan: %+v %v", planned, err)
	}
	// Without a mail ceiling of write, an instance may not send it.
	if _, err := tool.plan(s.kyceCtx(ctx, owner), owner, "", args); err == nil {
		t.Fatal("instance invited without the right to send mail")
	}
	if out, err := tool.do(ctx, owner, planned); err != nil || !strings.Contains(out, "gast@example.test") {
		t.Fatalf("do: %q %v", out, err)
	}
	if sent := provider.Sent(); len(sent) != 1 || !bytes.Contains(sent[0].Data, []byte("method=REQUEST")) {
		t.Fatalf("sent: %d", len(sent))
	}
}
