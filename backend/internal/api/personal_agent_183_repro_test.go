package api

import (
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
