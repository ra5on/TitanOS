package api

import (
	"strings"
	"testing"

	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// The owner's chat of 30.11.2026 (PLAN §146): after "neue Notiz … anlegen"
// the follow-ups "berechne das Ergebnis und füge noch hinzu" and "kannst
// du noch einen Code-Block hinzufügen" name no note – the note tools come
// along from the chat all the same.
func TestPersonalHistoryAreas158(t *testing.T) {
	h := []personalTurn{
		{Prompt: "Wie wird das Wetter?", Answer: "Sonnig."},
		{Prompt: "kannst du eine neue notiz mit dem title KK-KM anlegen", Answer: "Die Notiz KK-KM wurde vorbereitet – bitte freigeben."},
		{Prompt: "berechne das ergebnis und füge noch hinzu: 1+1=", Answer: "2"},
	}
	got := personalHistoryAreas(h)
	if !strings.Contains(strings.Join(got, ","), "notes") {
		t.Fatalf("areas %v", got)
	}
	if len(personalHistoryAreas(nil)) != 0 {
		t.Fatal("no history, no areas")
	}
}

func TestPersonalClaimsChange158(t *testing.T) {
	for text, want := range map[string]bool{
		"Die Berechnung wurde der Notiz KK-KM hinzugefügt.": true,
		"Ich habe die Notiz aktualisiert.":                  true,
		"Die Notiz KK-KM wurde angelegt.":                   true,
		"Soll ich das der Notiz hinzufügen?":                false,
		"Die Anfügung wird nach deiner Freigabe ergänzt.":   false,
		"In 56170 sind es 3 °C.":                            false,
	} {
		if personalClaimsChange(text) != want {
			t.Errorf("%q: want %v", text, want)
		}
	}
}

// Through the loop: an answer that says "hinzugefügt" without a call gets the note.
func TestPersonalAgentNoFalseDone158(t *testing.T) {
	ts, _, model, _ := personalNetFixture(t)
	model.add(personalTextReply("Die Berechnung wurde der Notiz hinzugefügt."))
	j := personalHTTP[pa.Job](t, ts, ts.client, "POST", "/jobs", pa.Request{RequestID: "fd-1", Tool: "chat.ask", Prompt: "füge noch 1+1=2 hinzu"})
	workOne(t, ts.server)
	got := personalHTTP[pa.Job](t, ts, ts.client, "GET", "/jobs/"+j.ID, nil)
	if got.Result == nil || !strings.Contains(got.Result.Text, "Nicht ausgeführt: In dieser Antwort wurde nichts geändert") {
		t.Fatalf("answer %+v", got.Result)
	}
}
