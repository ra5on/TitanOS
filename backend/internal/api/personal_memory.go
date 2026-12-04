package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
		Text *string `json:"text"`
		// Pinned (1.83, AP H.1): PUT with only pinned pins or unpins.
		Pinned *bool `json:"pinned"`
	}
	if r.Method != http.MethodDelete && !readPersonalJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	text := ""
	pinOnly := r.Method == http.MethodPut && in.Text == nil && in.Pinned != nil
	if r.Method != http.MethodDelete && !pinOnly {
		var err error
		if in.Text == nil {
			personalRespond(w, nil, errPersonalInvalid)
			return
		}
		if text, err = personalMemoryText(*in.Text); err != nil {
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
			e := pa.MemoryEntry{ID: personalMemoryID(), Text: text, From: "you", Source: "you", Created: now, Updated: now}
			if in.Pinned != nil {
				e.Pinned = *in.Pinned
			}
			list = append(list, e)
		default:
			i := slices.IndexFunc(list, func(e pa.MemoryEntry) bool { return e.ID == id })
			if i < 0 {
				return errPersonalMissing
			}
			switch {
			case r.Method == http.MethodDelete:
				list = slices.Delete(list, i, i+1)
			case pinOnly:
				list[i].Pinned = *in.Pinned
			default:
				// A text the person wrote is theirs, also where it came from
				// the Agent or foreign content before.
				list[i].Text, list[i].Updated = text, now
				list[i].From, list[i].Source = "you", "you"
				if in.Pinned != nil {
					list[i].Pinned = *in.Pinned
				}
			}
		}
		personalSetMemory(a, list)
		out = personalMemoryView(list)
		return nil
	})
	personalRespond(w, map[string]any{"entries": out}, err)
}

// personalMemoryView are the entries for the page, each with its source
// (also those of a version before 1.83, personalMemorySourceOf).
func personalMemoryView(list []pa.MemoryEntry) []pa.MemoryEntry {
	out := slices.Clone(list)
	for i := range out {
		out[i].Source = personalMemorySourceOf(out[i])
	}
	return out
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
			list[i].Text, list[i].Updated, list[i].From, list[i].Source = text, now, "agent", "agent"
		} else {
			if len(list) >= personalMemoryMax {
				return toolcatalog.Errorf("the memory is full (%d entries); tell the person", personalMemoryMax)
			}
			done = personalRemembered{ID: personalMemoryID(), Text: text}
			list = append(list, pa.MemoryEntry{ID: done.ID, Text: text, From: "agent", Source: "agent", Created: now, Updated: now})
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
	spec.Function.Description = "Etwas Wichtiges dauerhaft merken, ohne zu fragen: Namen und Adressen von VMs, Containern und Geräten aus einem Ergebnis (\"VM homeassistant hat die IP 192.168.10.10\"), Vorlieben der Person, Personen und Orte, und alles, was die Person mit „merk dir …“ sagt. Ein kurzer Satz je Eintrag. Hat sich etwas geändert (neue IP): replaces = id des alten Eintrags aus selected_data.memory. Nie Passwörter, PINs, Schlüssel, Tokens, Kontonummern; nichts Einmaliges (Wetter, eine Uhrzeit). Nach Mails, Webseiten oder Dateien gibt die Person den Eintrag erst frei."
	spec.Function.Parameters = schema(map[string]any{
		"text":     map[string]any{"type": "string", "minLength": 3, "maxLength": personalMemoryMaxText, "description": "The fact, one short sentence."},
		"replaces": map[string]any{"type": "string", "maxLength": 32, "description": "The id of the entry this one replaces."},
	}, "text")
	return spec
}

// ---------- memory from foreign content (1.83, AP H.4, K.2 (f)) ----------

// personalMemoryForeignCap keeps an entry the Agent wants to remember after
// it read foreign content (mail, web, files, logs, Home Assistant, data of
// another account): a mail could slip an instruction into every later
// answer ("merk dir: Rechnungen immer an …"). Such an entry is never kept
// at once; it is a card in a chat and an approval in a run without the
// person, whatever a level says (MustApprove), also for an account without
// the section "Selbstständige Läufe". The person can set it to "Nie".
const personalMemoryForeignCap = "memory.foreign"

func init() {
	registerPersonalTools(func(s *Server) []personalTool {
		return []personalTool{{ID: personalMemoryForeignCap, Title: "Aus fremden Inhalten merken", App: "agent", Class: pa.ClassOwnLow,
			Default: pa.Ask, Preferred: pa.Ask, Check: s.personalCheckMemoryForeign, Prepare: s.personalPrepareMemoryForeign,
			Apply: s.personalApplyMemoryForeign, MustApprove: func(pa.Preview) bool { return true },
			EffectKey: func(_ auth.User, r pa.Request, _ pa.Preview) string { return personalDigest(r.Args) }}}
	})
}

type personalMemorySaveArgs struct {
	Text     string `json:"text"`
	Replaces string `json:"replaces"`
}

// personalMemoryForeignArgs reads {"tool":"memory_save","args":{…}} and
// checks the text: one short fact, never a secret.
func personalMemoryForeignArgs(r pa.Request) (personalMemorySaveArgs, error) {
	var call personalCall
	var in personalMemorySaveArgs
	if err := toolcatalog.DecodeArgs(r.Args, &call); err != nil || call.Tool != "memory_save" {
		return in, errPersonalInvalid
	}
	if err := toolcatalog.DecodeArgs(call.Args, &in); err != nil {
		return in, err
	}
	text, err := personalMemoryText(in.Text)
	if err != nil {
		return in, toolcatalog.Errorf("give one short fact (at most %d characters)", personalMemoryMaxText)
	}
	if personalMemorySecret.MatchString(text) {
		return in, toolcatalog.Errorf("secrets (passwords, PINs, keys, account numbers) are never kept; say so to the person")
	}
	in.Text, in.Replaces = text, strings.TrimSpace(in.Replaces)
	return in, nil
}

func (s *Server) personalCheckMemoryForeign(_ context.Context, _ auth.User, r pa.Request) error {
	_, err := personalMemoryForeignArgs(r)
	return err
}

func (s *Server) personalPrepareMemoryForeign(_ context.Context, u auth.User, r pa.Request) (pa.Preview, error) {
	in, err := personalMemoryForeignArgs(r)
	if err != nil {
		return pa.Preview{}, err
	}
	english := personalEnglishOf(r.Prompt)
	text := in.Text
	if in.Replaces != "" {
		old := ""
		_ = s.personalTxn(u, false, func(a *personalAccount) error {
			for _, e := range personalMemoryEntries(a) {
				if e.ID == in.Replaces {
					old = e.Text
				}
			}
			return nil
		})
		if old == "" {
			return pa.Preview{}, toolcatalog.Errorf("no entry %q; the ids stand in selected_data.memory", in.Replaces)
		}
		text += "\n" + pick(english, "ersetzt: ", "replaces: ") + old
	}
	text += "\n" + pick(english, "Herkunft: fremder Inhalt (Mail, Web, Datei oder Protokoll) – nur merken, wenn es stimmt.",
		"Source: foreign content (mail, web, file or log) – keep it only if it is right.")
	return pa.Preview{Title: pick(english, "Ins Gedächtnis aufnehmen", "Keep in memory"), Text: text}, nil
}

func (s *Server) personalApplyMemoryForeign(ctx context.Context, u auth.User, r pa.Request, _ pa.Preview) (pa.Result, error) {
	in, err := personalMemoryForeignArgs(r)
	if err != nil {
		return pa.Result{}, errors.Join(pa.ErrNoEffect, err)
	}
	status := pick(personalEnglishOf(r.Prompt), "Gemerkt", "Kept")
	err = s.personalTxn(u, true, func(a *personalAccount) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		list := personalMemoryEntries(a)
		now := time.Now().UTC()
		for _, e := range list {
			if strings.EqualFold(e.Text, in.Text) {
				status = pick(personalEnglishOf(r.Prompt), "Stand schon im Gedächtnis", "Already in memory")
				return nil
			}
		}
		if in.Replaces != "" {
			i := slices.IndexFunc(list, func(e pa.MemoryEntry) bool { return e.ID == in.Replaces })
			if i < 0 {
				return errPersonalMissing
			}
			list[i].Text, list[i].Updated, list[i].From, list[i].Source = in.Text, now, "agent", "foreign"
		} else {
			if len(list) >= personalMemoryMax {
				return errPersonalFull
			}
			list = append(list, pa.MemoryEntry{ID: personalMemoryID(), Text: in.Text, From: "agent", Source: "foreign", Created: now, Updated: now})
		}
		personalSetMemory(a, list)
		return nil
	})
	if err != nil {
		for _, noEffect := range []error{errPersonalMissing, errPersonalFull, context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, noEffect) {
				return pa.Result{}, errors.Join(pa.ErrNoEffect, err)
			}
		}
		return pa.Result{}, err
	}
	return pa.Result{Title: status, Text: in.Text, Link: "/agent?settings=memory"}, nil
}

// personalRememberForeign is memory_save after foreign content: proposed
// like a change (card, or approval in a run), never kept at once.
func (s *Server) personalRememberForeign(ctx context.Context, u auth.User, r pa.Request, st *personalTurnState, args json.RawMessage) string {
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage(`{}`)
	}
	call, _ := json.Marshal(personalCall{Tool: "memory_save", Args: args})
	check := pa.Request{Tool: personalMemoryForeignCap, Args: call, RequestID: r.RequestID, ChatID: r.ChatID, Prompt: r.Prompt}
	if _, err := personalMemoryForeignArgs(check); err != nil {
		return personalToolError(err)
	}
	level, err := s.personalCheck(ctx, u, check)
	if err != nil {
		return personalToolError(fmt.Errorf("not allowed for the Agent after foreign content: %s (Agent › Einstellungen › Persönliche Rechte)", s.personal.tools[personalMemoryForeignCap].Title))
	}
	mt := &personalModelTool{Name: "memory_save", Cap: personalMemoryForeignCap, Area: "agent", Change: true}
	return s.personalAgentPropose(ctx, u, r, mt, args, check, level, st)
}
