package api

import (
	"encoding/json"
	"strings"
	"testing"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.75: notify_me reaches the bell of the account it works for, three
// times at most in one answer.
func TestPersonalNotifyMe(t *testing.T) {
	ts := personalFixture(t)
	owner, _ := ts.users.Get("alex")
	st := &personalTurnState{}
	if out := ts.server.personalNotifyMe(owner, st, pa.Request{ChatID: "c1"}, json.RawMessage(`{"text":"x"}`)); !strings.Contains(out, "error") {
		t.Fatalf("too short: %s", out)
	}
	for i := range 3 {
		if out := ts.server.personalNotifyMe(owner, st, pa.Request{ChatID: "c1"}, json.RawMessage(`{"text":"Sicherung   Fotos ist fehlgeschlagen."}`)); !strings.Contains(out, `"ok":true`) {
			t.Fatalf("message %d: %s", i, out)
		}
	}
	if out := ts.server.personalNotifyMe(owner, st, pa.Request{}, json.RawMessage(`{"text":"noch eine"}`)); !strings.Contains(out, "error") {
		t.Fatalf("a fourth: %s", out)
	}
	found := 0
	for _, m := range ts.server.opts.Notify.Messages() {
		if m.Kind == "personal_agent_message" {
			found++
			if m.Text != "Sicherung Fotos ist fehlgeschlagen." || m.Link != "/agent?chat=c1" || len(m.To) != 1 || m.To[0] != "alex" {
				t.Fatalf("bell: %+v", m)
			}
		}
	}
	if found != 3 {
		t.Fatalf("bell messages: %d", found)
	}
}
