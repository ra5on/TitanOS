package api

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

func TestPersonalCompactKeepsNewestWhole(t *testing.T) {
	big := strings.Repeat("ä", 3000) // 6000 bytes, cut inside must stay valid UTF-8
	var msgs []agent.Message
	msgs = append(msgs, agent.Message{Role: "system", Content: "s"}, agent.Message{Role: "user", Content: "u"})
	for range 8 {
		msgs = append(msgs, agent.Message{Role: "assistant", Thinking: strings.Repeat("t", 2000)}, agent.Message{Role: "tool", Content: big})
	}
	personalCompact(msgs, 16384)
	whole, short := 0, 0
	for _, m := range msgs {
		if m.Role != "tool" {
			continue
		}
		if !utf8.ValidString(m.Content) {
			t.Fatal("cut inside a character")
		}
		if m.Content == big {
			whole++
		} else if strings.HasSuffix(m.Content, personalCompactNote) {
			short++
		}
	}
	if whole != personalKeepFull || short != 8-personalKeepFull {
		t.Fatalf("whole %d, short %d", whole, short)
	}
	if msgs[2].Thinking != "" || msgs[len(msgs)-2].Thinking == "" {
		t.Fatal("thinking: old kept or newest dropped")
	}
	// Small conversations stay as they are.
	small := []agent.Message{{Role: "tool", Content: "kurz"}}
	personalCompact(small, 16384)
	if small[0].Content != "kurz" {
		t.Fatal("changed a short conversation")
	}
}

func TestPersonalPlanProgress(t *testing.T) {
	st := &personalTurnState{}
	if !strings.Contains(st.notePlan(json.RawMessage(`{"done":[1]}`)), "error") {
		t.Fatal("done without a plan")
	}
	st.notePlan(json.RawMessage(`{"steps":["Fotos suchen","Nach Jahr ordnen","Prüfen"]}`))
	if line := st.planLine(); !strings.Contains(line, "1 ☐ Fotos suchen") || strings.Contains(line, "erledigt") {
		t.Fatalf("plan line: %s", line)
	}
	st.notePlan(json.RawMessage(`{"done":[1,2,9]}`))
	st.notePlan(json.RawMessage(`{"done":[3]}`))
	if line := st.planLine(); !strings.Contains(line, "3 ☑ Prüfen") || !strings.Contains(line, "alles erledigt") {
		t.Fatalf("plan line done: %s", line)
	}
	if len(st.plan) != 3 {
		t.Fatalf("plan for Details: %v", st.plan)
	}
}

func TestPersonalSampling(t *testing.T) {
	if o := personalSampling("qwen3.6:27b", "medium"); o["temperature"] != 0.6 || o["top_k"] != 20 {
		t.Fatalf("qwen thinking: %v", o)
	}
	if o := personalSampling("qwen3.5:9b", false); o["temperature"] != 0.7 || o["top_p"] != 0.8 {
		t.Fatalf("qwen without thinking: %v", o)
	}
	if o := personalSampling("gemma4:26b", nil); o["top_k"] != 64 {
		t.Fatalf("gemma: %v", o)
	}
	// 1.83 (I.7): the maker's recommendation, documented in the code.
	if o := personalSampling("gpt-oss:20b", "medium"); o["temperature"] != 1.0 || o["top_p"] != 1.0 || len(o) != 2 {
		t.Fatalf("gpt-oss: %v", o)
	}
	if o := personalSampling("llama3.2", "high"); o != nil {
		t.Fatalf("other models keep their own: %v", o)
	}
}
