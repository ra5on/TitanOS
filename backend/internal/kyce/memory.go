package kyce

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Memory are Kyce's two small texts (docs/KYCE-AGENT-SPEC.md "Gedächtnis"):
// Memory, Kyce's notes (environment, ways, lessons), and User, the
// person's profile (preferences, habits, corrections). At the start of a
// run both go into the system prompt as a fixed snapshot, so changes count
// from the next run on and the prefix stays stable.
type Memory struct {
	Memory string `json:"memory"`
	User   string `json:"user"`
}

// MemorySep separates the entries of one text.
const MemorySep = "\n§\n"

// MemoryLimits are the limits of the specification in characters (code
// points, separators included).
var MemoryLimits = map[string]int{"memory": 2200, "user": 1375}

func (m Memory) text(target string) string {
	if target == "user" {
		return m.User
	}
	return m.Memory
}

func (m *Memory) set(target, text string) {
	if target == "user" {
		m.User = text
	} else {
		m.Memory = text
	}
}

// Entries are the entries of a text, blank ones left out.
func Entries(text string) []string {
	var out []string
	for _, e := range strings.Split(text, MemorySep) {
		if strings.TrimSpace(e) != "" {
			out = append(out, strings.TrimSpace(e))
		}
	}
	return out
}

func joinEntries(entries []string) string { return strings.Join(entries, MemorySep) }

// percent rounds half up as the Android app does (Math.round).
func percent(n, limit int) int { return int(math.Floor(float64(n)*100/float64(limit) + 0.5)) }

func memoryName(target string) string {
	if target == "user" {
		return "Profil"
	}
	return "Gedächtnis"
}

// MemoryArgs are the fields of the tool memory.
type MemoryArgs struct {
	Target  string `json:"target"`
	Action  string `json:"action"`
	Content string `json:"content"`
	Old     string `json:"old"`
}

func memoryTarget(t string) (string, error) {
	if t == "" {
		t = "memory"
	}
	if _, ok := MemoryLimits[t]; !ok {
		return "", errors.New("target ist memory oder user")
	}
	return t, nil
}

// findEntry is the one entry containing old.
func findEntry(entries []string, old string) (int, error) {
	if strings.TrimSpace(old) == "" {
		return 0, errors.New("old fehlt: ein eindeutiger Ausschnitt des Eintrags")
	}
	at := -1
	for i, e := range entries {
		if strings.Contains(e, old) {
			if at >= 0 {
				return 0, errors.New("old passt auf mehrere Einträge; längeren Ausschnitt nehmen")
			}
			at = i
		}
	}
	if at < 0 {
		return 0, fmt.Errorf("Kein Eintrag enthält „%s“", cut(old, 80))
	}
	return at, nil
}

// memoryFull is the answer to an add or patch beyond the limit: every
// entry, so the model can merge them.
func memoryFull(target string, entries []string, wanted int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Fehler: %s voll: %d von %d Zeichen. Nichts gespeichert. Fasse Einträge mit patch zusammen oder entferne überholte mit remove, dann versuche es erneut. Einträge:", memoryName(target), wanted, MemoryLimits[target])
	for i, e := range entries {
		fmt.Fprintf(&b, "\n%d. %s", i+1, e)
	}
	return b.String()
}

// Apply runs the tool memory on m: add, patch or remove one entry. It
// returns the answer for the model and whether m changed. A text beyond the
// limit is not saved; the answer then starts with "Fehler: " and lists
// every entry. Errors are for the model as well.
func (m *Memory) Apply(raw json.RawMessage) (string, bool, error) {
	var a MemoryArgs
	if err := decodeArgs(raw, &a); err != nil {
		return "", false, err
	}
	target, err := memoryTarget(a.Target)
	if err != nil {
		return "", false, err
	}
	content := strings.TrimSpace(a.Content)
	list := Entries(m.text(target))
	switch a.Action {
	case "add", "patch":
		if content == "" {
			return "", false, errors.New("content fehlt")
		}
		for _, l := range strings.Split(content, "\n") {
			if strings.TrimSpace(l) == "§" {
				return "", false, errors.New("Ein Eintrag enthält keine Trennzeile §")
			}
		}
		if why := Refused(content); why != "" {
			return "", false, errors.New("Nicht gespeichert: " + why)
		}
		if a.Action == "add" {
			for _, e := range list {
				if e == content {
					return "Schon gespeichert.", false, nil
				}
			}
			list = append(list, content)
		} else {
			i, err := findEntry(list, a.Old)
			if err != nil {
				return "", false, err
			}
			list[i] = content
		}
	case "remove":
		i, err := findEntry(list, a.Old)
		if err != nil {
			return "", false, err
		}
		list = append(list[:i], list[i+1:]...)
	default:
		return "", false, errors.New("action ist add, patch oder remove")
	}
	text := joinEntries(list)
	n, limit := runes(text), MemoryLimits[target]
	if n > limit {
		return memoryFull(target, Entries(m.text(target)), n), false, nil
	}
	m.set(target, text)
	done := ": geändert"
	switch a.Action {
	case "remove":
		done = ": Eintrag entfernt"
	case "add":
		done = ": gespeichert"
	}
	return fmt.Sprintf("%s%s (%d %% von %d Zeichen). Gilt ab dem nächsten Auftrag.", memoryName(target), done, percent(n, limit), limit), true, nil
}

// SetText is the person's own edit in the settings: the whole text, with
// the same limit and checks.
func (m *Memory) SetText(target, text string) error {
	if _, ok := MemoryLimits[target]; !ok {
		return errors.New("Unbekannter Bereich")
	}
	clean := joinEntries(Entries(strings.ReplaceAll(text, "\r", "")))
	n, limit := runes(clean), MemoryLimits[target]
	if n > limit {
		return fmt.Errorf("%s zu lang: %d von %d Zeichen", memoryName(target), n, limit)
	}
	for _, e := range Entries(clean) {
		if why := Refused(e); why != "" {
			return fmt.Errorf("„%s“ %s", cut(e, 60), why)
		}
	}
	m.set(target, clean)
	return nil
}

// Snapshot is the block for the system prompt with the headers of the
// specification.
func (m Memory) Snapshot() string {
	var b strings.Builder
	for _, t := range []string{"memory", "user"} {
		text, limit := m.text(t), MemoryLimits[t]
		if t == "user" {
			b.WriteString("\n\nPROFIL (")
		} else {
			b.WriteString("GEDÄCHTNIS (")
		}
		fmt.Fprintf(&b, "%d %% von %d Zeichen)\n", percent(runes(text), limit), limit)
		if strings.TrimSpace(text) == "" {
			b.WriteString("(leer)")
		} else {
			b.WriteString(text)
		}
	}
	return b.String()
}

// MemoryView is the memory for the settings page.
type MemoryView struct {
	Text  string `json:"text"`
	Limit int    `json:"limit"`
	Used  int    `json:"used"`
}

// View is {memory, user} with limit and characters used.
func (m Memory) View() map[string]MemoryView {
	out := map[string]MemoryView{}
	for _, t := range []string{"memory", "user"} {
		out[t] = MemoryView{Text: m.text(t), Limit: MemoryLimits[t], Used: runes(m.text(t))}
	}
	return out
}

// decodeArgs reads tool arguments; missing arguments are an empty object.
func decodeArgs(raw json.RawMessage, v any) error {
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("Argumente nicht lesbar: %v", err)
	}
	return nil
}
