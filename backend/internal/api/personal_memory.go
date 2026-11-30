package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.59 (PLAN §145, owner 30.11.2026: "dass der Agent sich eigenständig
// Sachen merken kann, die wichtig sind … eine IP von einer virtuellen
// Maschine … die IP und den Namen", "einzelne Gedächtniseinträge"): the
// memory of an account is a list of entries with who wrote them ("du" or
// "der Agent") and when. The Agent adds and updates entries by itself
// (memory_save, no card: decision "Merkt selbst"), never secrets; under
// the answer stands "Gemerkt: …" with "Rückgängig". Memory []string keeps
// the texts for 1.58 and before; a list changed by an older version is
// taken back on the next read (personalMemoryEntries).

const (
	personalMemoryMax     = 100
	personalMemoryMaxText = 2048
)

// personalMemorySecret are texts the Agent never keeps (also when asked):
// passwords, PINs, keys, tokens, account numbers.
var personalMemorySecret = regexp.MustCompile(`(?i)(passw|kennwort|token|api[ _-]?key|secret|geheim|\bpin\b|\bpuk\b|\btan\b|iban|kreditkart|credit card|private key|privater schlüssel|recovery|wiederherstellungs|\b\d{12,}\b|\b[A-Z]{2}\d{2}(?: ?[0-9A-Z]{4}){3,}\b)`)

func personalMemoryID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// personalMemoryEntries are the entries of an account. A list an older
// version wrote (only texts) is taken over: entries whose text is still
// there stay, new texts count as the person's.
func personalMemoryEntries(a *personalAccount) []pa.MemoryEntry {
	if personalMemoryInSync(a) {
		return slices.Clone(a.Memories)
	}
	byText := map[string]pa.MemoryEntry{}
	for _, e := range a.Memories {
		byText[e.Text] = e
	}
	out := make([]pa.MemoryEntry, 0, len(a.Memory))
	for _, text := range a.Memory {
		if e, ok := byText[text]; ok {
			out = append(out, e)
			delete(byText, text)
			continue
		}
		out = append(out, pa.MemoryEntry{ID: personalMemoryID(), Text: text, From: "you"})
	}
	return out
}

// personalMemoryInSync reports whether the entries match the texts.
func personalMemoryInSync(a *personalAccount) bool {
	if len(a.Memories) != len(a.Memory) {
		return false
	}
	for i := range a.Memory {
		if a.Memories[i].Text != a.Memory[i] {
			return false
		}
	}
	return true
}

func personalSetMemory(a *personalAccount, entries []pa.MemoryEntry) {
	a.Memories = entries
	a.Memory = make([]string, len(entries))
	for i, e := range entries {
		a.Memory[i] = e.Text
	}
}

func personalMemoryText(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || len(text) > personalMemoryMaxText {
		return "", errPersonalInvalid
	}
	return text, nil
}

// personalMemoryEntry: POST /memory/entries {text} adds, PUT
// /memory/entries/{id} {text} changes, DELETE removes one entry.
func (s *Server) personalMemoryEntry(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if r.Method != http.MethodDelete && !readPersonalJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	text := ""
	if r.Method != http.MethodDelete {
		var err error
		if text, err = personalMemoryText(in.Text); err != nil {
			personalRespond(w, nil, err)
			return
		}
	}
	var out []pa.MemoryEntry
	err := s.personalTxn(currentUser(r), true, func(a *personalAccount) error {
		list := personalMemoryEntries(a)
		now := time.Now().UTC()
		switch r.Method {
		case http.MethodPost:
			if len(list) >= personalMemoryMax {
				return errPersonalInvalid
			}
			list = append(list, pa.MemoryEntry{ID: personalMemoryID(), Text: text, From: "you", Created: now, Updated: now})
		default:
			i := slices.IndexFunc(list, func(e pa.MemoryEntry) bool { return e.ID == id })
			if i < 0 {
				return errPersonalMissing
			}
			if r.Method == http.MethodDelete {
				list = slices.Delete(list, i, i+1)
			} else {
				list[i].Text, list[i].Updated = text, now
				list[i].From = "you"
			}
		}
		personalSetMemory(a, list)
		out = list
		return nil
	})
	personalRespond(w, map[string]any{"entries": out}, err)
}

// personalRemembered is one entry an answer kept, for "Gemerkt: …" and its
// "Rückgängig" (Old is the text before an update).
type personalRemembered struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Old  string `json:"old,omitempty"`
}

// personalRemember is the tool memory_save: a new entry, or an entry the
// model names by its id (replaces) with a new text.
func (s *Server) personalRemember(u auth.User, st *personalTurnState, args json.RawMessage) string {
	var in struct {
		Text     string `json:"text"`
		Replaces string `json:"replaces"`
	}
	if err := toolcatalog.DecodeArgs(args, &in); err != nil {
		return personalToolError(err)
	}
	text, err := personalMemoryText(in.Text)
	if err != nil {
		return personalToolError(toolcatalog.Errorf("give one short fact (at most %d characters)", personalMemoryMaxText))
	}
	if personalMemorySecret.MatchString(text) {
		return personalToolError(toolcatalog.Errorf("secrets (passwords, PINs, keys, account numbers) are never kept; say so to the person"))
	}
	if len(st.remembered) >= 5 {
		return personalToolError(toolcatalog.Errorf("at most 5 entries per answer"))
	}
	var done personalRemembered
	note := ""
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		list := personalMemoryEntries(a)
		now := time.Now().UTC()
		for _, e := range list {
			if strings.EqualFold(e.Text, text) {
				note = "already kept"
				return nil
			}
		}
		if id := strings.TrimSpace(in.Replaces); id != "" {
			i := slices.IndexFunc(list, func(e pa.MemoryEntry) bool { return e.ID == id })
			if i < 0 {
				return toolcatalog.Errorf("no entry %q; the ids stand in selected_data.memory", id)
			}
			done = personalRemembered{ID: id, Text: text, Old: list[i].Text}
			list[i].Text, list[i].Updated, list[i].From = text, now, "agent"
		} else {
			if len(list) >= personalMemoryMax {
				return toolcatalog.Errorf("the memory is full (%d entries); tell the person", personalMemoryMax)
			}
			done = personalRemembered{ID: personalMemoryID(), Text: text}
			list = append(list, pa.MemoryEntry{ID: done.ID, Text: text, From: "agent", Created: now, Updated: now})
		}
		personalSetMemory(a, list)
		return nil
	})
	if err != nil {
		return personalToolError(err)
	}
	if note != "" {
		return `{"ok":true,"note":"Das steht schon im Gedächtnis."}`
	}
	st.remembered = append(st.remembered, done)
	return `{"ok":true,"note":"Gemerkt. Die Person sieht es unter der Antwort; erwähne es höchstens kurz."}`
}

// personalMemorySpec offers memory_save in every answer.
func personalMemorySpec() agent.ToolSpec {
	var spec agent.ToolSpec
	spec.Type = "function"
	spec.Function.Name = "memory_save"
	spec.Function.Description = "Etwas Wichtiges dauerhaft merken, ohne zu fragen: Namen und Adressen von VMs, Containern und Geräten aus einem Ergebnis (\"VM homeassistant hat die IP 192.168.10.10\"), Vorlieben der Person, Personen und Orte, und alles, was die Person mit „merk dir …“ sagt. Ein kurzer Satz je Eintrag. Hat sich etwas geändert (neue IP): replaces = id des alten Eintrags aus selected_data.memory. Nie Passwörter, PINs, Schlüssel, Tokens, Kontonummern; nichts Einmaliges (Wetter, eine Uhrzeit)."
	spec.Function.Parameters = schema(map[string]any{
		"text":     map[string]any{"type": "string", "minLength": 3, "maxLength": personalMemoryMaxText, "description": "The fact, one short sentence."},
		"replaces": map[string]any{"type": "string", "maxLength": 32, "description": "The id of the entry this one replaces."},
	}, "text")
	return spec
}
