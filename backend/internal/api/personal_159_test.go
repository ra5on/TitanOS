package api

import (
	"strings"
	"testing"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

type personalMemoryOut struct {
	Items   []string         `json:"items"`
	Entries []pa.MemoryEntry `json:"entries"`
}

// 1.59 (PLAN §145): the owner's example – after a ping the Agent keeps the
// name and the IP of the VM by itself, says so under the answer, a new IP
// replaces the entry, secrets are never kept.
func TestPersonalAgentRemembers159(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	model.add(personalCallReply("memory_save", `{"text":"VM homeassistant hat die IP 192.168.10.10"}`),
		personalTextReply("homeassistant (192.168.10.10) ist erreichbar. Ich habe mir die IP gespeichert."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "m-1", Tool: "chat.ask", Prompt: "Ping 3 mal Home assistant"})
	workOne(t, ts.server)
	if !model.requests[0].offers("memory_save") {
		t.Fatal("memory_save not offered")
	}
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || !strings.Contains(string(got.Result.Data), `"remembered":[{"id":"`) || strings.Contains(got.Result.Text, "Nicht ausgeführt") {
		t.Fatalf("answer %+v", got.Result)
	}
	mem := personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil)
	if len(mem.Entries) != 1 || mem.Entries[0].From != "agent" || mem.Items[0] != "VM homeassistant hat die IP 192.168.10.10" {
		t.Fatalf("memory %+v", mem)
	}
	id := mem.Entries[0].ID
	// The next question carries the entry with its id; a new IP replaces it.
	model.add(personalCallReply("memory_save", `{"text":"VM homeassistant hat die IP 192.168.10.11","replaces":"`+id+`"}`), personalTextReply("Neue IP."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "m-2", Tool: "chat.ask", Prompt: "Pinge homeassistant"})
	workOne(t, ts.server)
	if !strings.Contains(model.last().Messages[1].Content, id+": VM homeassistant") {
		t.Fatalf("the memory without ids: %s", model.last().Messages[1].Content)
	}
	mem = personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil)
	if len(mem.Entries) != 1 || mem.Entries[0].ID != id || !strings.HasSuffix(mem.Entries[0].Text, ".11") {
		t.Fatalf("not replaced %+v", mem)
	}
	// A secret is refused, also when asked for.
	model.add(personalCallReply("memory_save", `{"text":"Mein WLAN-Passwort ist geheim123"}`), personalTextReply("Das merke ich mir nicht."))
	personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "m-3", Tool: "chat.ask", Prompt: "Merk dir mein WLAN-Passwort geheim123"})
	workOne(t, ts.server)
	if res := model.last().toolResult("memory_save"); !strings.Contains(res, "never kept") {
		t.Fatalf("secret: %s", res)
	}
	if mem = personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil); len(mem.Entries) != 1 {
		t.Fatalf("secret kept %+v", mem)
	}
}

// The entries of the settings: add, change, delete; a list an older
// version wrote as texts is taken over with stable ids.
func TestPersonalMemoryEntries159(t *testing.T) {
	ts, _, _, _ := personalNetFixture(t)
	personalHTTP[map[string]any](t, ts, ts.client, "PUT", "/memory", map[string]any{"items": []string{"Ich wohne in 56170", "Verein: Mainz 05"}})
	a := personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil)
	b := personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil)
	if len(a.Entries) != 2 || a.Entries[0].ID != b.Entries[0].ID || a.Entries[0].From != "you" {
		t.Fatalf("taken over %+v / %+v", a, b)
	}
	out := personalHTTP[personalMemoryOut](t, ts, ts.client, "POST", "/memory/entries", map[string]any{"text": "  Router   192.168.10.1 "})
	if len(out.Entries) != 3 || out.Entries[2].Text != "Router 192.168.10.1" {
		t.Fatalf("add %+v", out)
	}
	out = personalHTTP[personalMemoryOut](t, ts, ts.client, "PUT", "/memory/entries/"+out.Entries[0].ID, map[string]any{"text": "Ich wohne in 56410"})
	if out.Entries[0].Text != "Ich wohne in 56410" {
		t.Fatalf("change %+v", out)
	}
	out = personalHTTP[personalMemoryOut](t, ts, ts.client, "DELETE", "/memory/entries/"+out.Entries[1].ID, nil)
	if len(out.Entries) != 2 {
		t.Fatalf("delete %+v", out)
	}
	mem := personalHTTP[personalMemoryOut](t, ts, ts.client, "GET", "/memory", nil)
	if strings.Join(mem.Items, "|") != "Ich wohne in 56410|Router 192.168.10.1" {
		t.Fatalf("texts for older versions %v", mem.Items)
	}
	if res, _ := ts.do(ts.client, "PUT", personalBase+"/memory/entries/nope", map[string]any{"text": "x"}); res.StatusCode != 404 {
		t.Fatalf("unknown id: %d", res.StatusCode)
	}
}
