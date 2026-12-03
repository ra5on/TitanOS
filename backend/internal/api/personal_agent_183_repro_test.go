package api

import (
	"encoding/json"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	pimstore "github.com/ra5on/TitanOS/backend/internal/pim/store"
	"strings"
	"testing"
)

func TestPersonal183ActionParamsRepro(t *testing.T) {
	known := map[string]bool{"tasks_create": true}
	action := `{"action":"tasks_create","params":{"title":"Backups einrichten"}}`
	name := `{"name":"tasks_create","arguments":{"title":"Backups einrichten"}}`
	cases := []struct {
		name, content string
		count         int
	}{
		{"screenshot fence", "```json\n" + action + "\n```\nWird gleich eingetragen – bitte freigeben.", 1},
		{"bare action", action, 1},
		{"bare name", name, 1},
		{"unknown action", `{"action":"kaufen","params":{}}`, 0},
		{"ordinary JSON", `{"name":"Anna","age":3}`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls, rest := personalTextCalls(tc.content, known)
			if len(calls) != tc.count {
				t.Fatalf("got %d calls, want %d", len(calls), tc.count)
			}
			if tc.count == 0 && rest != tc.content {
				t.Fatalf("ordinary JSON changed: %q", rest)
			}
			if tc.count == 1 && (calls[0].Function.Name != "tasks_create" || !strings.Contains(string(calls[0].Function.Arguments), "Backups einrichten") || strings.Contains(rest, "tasks_create")) {
				t.Fatalf("wrong tool or visible tool text: %+v / %q", calls, rest)
			}
		})
	}
}

func TestPersonal183FalseWritePromiseRepro(t *testing.T) {
	if !personalClaimsChange("Wird gleich eingetragen – bitte freigeben.") {
		t.Fatal("promise of an unconfirmed change not detected")
	}
}

func TestPersonal183ReminderRecoversThroughBroker(t *testing.T) {
	ts, pim, model, _ := personalNetFixture(t)
	if _, err := pim.CreateCollection(pimstore.Tasks, "alex", "backup", pimstore.Meta{Name: "Backup"}); err != nil {
		t.Fatal(err)
	}
	promise := "Wird gleich eingetragen – bitte freigeben."
	model.add(personalTextReply(promise), personalTextReply(`{"action":"tasks_create","params":{"title":"Backups einrichten"}}`), personalTextReply("Die Aufgabe wartet auf deine Freigabe."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "r183", Tool: "chat.ask", Prompt: "Erinnere mich um 20:25 Uhr an Backups einrichten."})
	workOne(t, ts.server)
	child := personalChild(t, ts, j.ID)
	if child.Request.Tool != "reminders.create" {
		t.Fatalf("unexpected child tool %q", child.Request.Tool)
	}
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || strings.Contains(got.Result.Text, "tasks_create") {
		t.Fatalf("answer: %+v", got.Result)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.requests) < 2 {
		t.Fatalf("no correction turn, got %d", len(model.requests))
	}
	for _, m := range model.requests[1].Messages {
		if m.Role == "user" && strings.Contains(m.Content, "Rufe tasks_create") {
			return
		}
	}
	t.Fatal("no correction request sent")
}

func TestPersonal183MixedCallsDoNotExecuteTwice(t *testing.T) {
	ts, _, model, f := personalNetFixture(t)
	content, _ := json.Marshal(`{"action":"ping","params":{"host":"example.org"}}` + "\n" + `{"action":"ping","params":{"host":"second.example"}}`)
	reply := `{"message":{"role":"assistant","content":` + string(content) + `,"tool_calls":[{"function":{"name":"ping","arguments":{"host":"example.org"}}}]},"done":true}`
	model.add(reply, personalTextReply("Beide geprüft."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "mixed183", Tool: "chat.ask", Prompt: "Bitte example.org und second.example anpingen."})
	workOne(t, ts.server)
	if len(f.pinged) != 2 || f.pinged[0] != "example.org" || f.pinged[1] != "second.example" {
		t.Fatalf("actual calls: %v", f.pinged)
	}
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || got.Result.Text != "Beide geprüft." {
		t.Fatalf("answer: %+v", got.Result)
	}
}
