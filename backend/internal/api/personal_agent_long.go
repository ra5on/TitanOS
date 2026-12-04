package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	pa "github.com/ra5on/TitanOS/backend/internal/personalagent"
)

// 1.75 (PLAN §150): what a long task needs from the loop – the context of
// a small local model stays small (older tool answers shortened, as
// Anthropic's "context engineering" calls the lightest compaction), and
// the model samples as its maker recommends.

// personalKeepFull is how many of the newest tool answers stay whole.
const personalKeepFull = 4

// personalCompactShort is what remains of an older tool answer.
const personalCompactShort = 700

// personalCompact shortens older tool answers and the thinking of older
// rounds once all of them together take more than about a third of the
// model's window (chars ≈ 3 per token; 16 384 tokens when unknown).
func personalCompact(msgs []agent.Message, window int) {
	if window <= 0 {
		window = 16384
	}
	limit := window // chars: about a third of the window in tokens × 3
	total := 0
	for _, m := range msgs {
		if m.Role == "tool" || m.Role == "assistant" {
			total += len(m.Content) + len(m.Thinking)
		}
	}
	if total <= limit {
		return
	}
	tools := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		m := &msgs[i]
		switch m.Role {
		case "tool":
			tools++
			if tools <= personalKeepFull || len(m.Content) <= personalCompactShort {
				continue
			}
			if strings.HasSuffix(m.Content, personalCompactNote) || strings.Contains(m.Content, personalCompactNote+"\n<<ENDE-") {
				continue
			}
			cut := personalCompactShort
			for cut > 0 && !utf8Start(m.Content[cut]) {
				cut--
			}
			end := ""
			if strings.HasPrefix(m.Content, "<<DATEN-") {
				// 1.83 (AP K.2 (a)): a shortened foreign result keeps its end
				// marker, so that nothing after it reads as outside the data.
				if mark, _, ok := strings.Cut(strings.TrimPrefix(m.Content, "<<DATEN-"), ">>"); ok && len(mark) <= 16 {
					end = "\n<<ENDE-" + mark + ">>"
				}
			}
			m.Content = m.Content[:cut] + personalCompactNote + end
		case "assistant":
			if tools > personalKeepFull/2 {
				m.Thinking = ""
			}
		}
	}
}

const personalCompactNote = " … [gekürzt: ältere Antwort; bei Bedarf das Werkzeug erneut aufrufen]"

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// personalSampling are the sampling values the model's maker recommends
// (model cards, 2026): Qwen 3.5/3.6 "thinking, precise" and "no thinking",
// Gemma 4; nil for other models, which keep their own.
func personalSampling(model string, think any) map[string]any {
	name := strings.ToLower(model)
	thinking := think != nil && think != false && think != "" && think != "off"
	switch {
	case strings.HasPrefix(name, "qwen3.5") || strings.HasPrefix(name, "qwen3.6") || strings.HasPrefix(name, "qwen3:") || strings.HasPrefix(name, "qwen3-"):
		if thinking {
			return map[string]any{"temperature": 0.6, "top_p": 0.95, "top_k": 20}
		}
		return map[string]any{"temperature": 0.7, "top_p": 0.8, "top_k": 20}
	case strings.HasPrefix(name, "gemma4") || strings.HasPrefix(name, "gemma-4"):
		return map[string]any{"temperature": 1.0, "top_p": 0.95, "top_k": 64}
	case strings.HasPrefix(name, "gpt-oss"):
		// 1.83 (I.7): OpenAI, github.com/openai/gpt-oss README, "Recommended
		// Sampling Parameters": "We recommend sampling with temperature=1.0
		// and top_p=1.0" (checked 04.12.2026); the same for every level.
		return map[string]any{"temperature": 1.0, "top_p": 1.0}
	}
	return nil
}

// personalNotifyMax bounds the messages of one answer.
const personalNotifyMax = 3

// personalNotifySpec lets the Agent tell its own account something by bell
// and push (1.75, PLAN §150): a result of a task that ran without the
// person looking, a warning it found. Only to the account it works for.
func personalNotifySpec() agent.ToolSpec {
	var spec agent.ToolSpec
	spec.Type = "function"
	spec.Function.Name = "notify_me"
	spec.Function.Description = "Der Person eine kurze Mitteilung schicken (Glocke und Handy), z. B. das Ergebnis einer geplanten Aufgabe oder eine Warnung, die du gefunden hast. Nur wenn es wichtig ist oder die Person darum bat; höchstens einmal je Sache."
	spec.Function.Parameters = schema(map[string]any{
		"text": map[string]any{"type": "string", "minLength": 3, "maxLength": 300, "description": "The message, one or two sentences."},
	}, "text")
	return spec
}

// personalNotifyMe sends the message of notify_me.
func (s *Server) personalNotifyMe(u auth.User, st *personalTurnState, r pa.Request, args json.RawMessage) string {
	var a struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(args, &a) != nil || len(strings.TrimSpace(a.Text)) < 3 {
		return personalToolError(errors.New("give text"))
	}
	if st.notified >= personalNotifyMax {
		return personalToolError(errors.New("enough messages in this answer"))
	}
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled || personalKey(current) != personalKey(u) {
		return personalToolError(errors.New("account unavailable"))
	}
	text := personalLimitText(strings.Join(strings.Fields(a.Text), " "), 300)
	// 1.83 (AP D.8): a run continued after a restart or a limit never sends
	// the same message twice.
	runKey := "notify:" + personalDigest(text)[:32]
	if st.run != nil && st.run.Keys[runKey] {
		st.notified++
		return `{"ok":true,"note":"Diese Mitteilung wurde in diesem Lauf schon gesendet."}`
	}
	link := "/agent"
	if r.ChatID != "" {
		link = "/agent?chat=" + r.ChatID
	}
	// 1.83 (AP J): a message of a run without the person always goes out;
	// one written in an interactive chat the person is looking at is part
	// of that answer (1.42). At most personalNotifyDaily a day (RAM).
	interactive := st.run == nil
	key := personalKey(current)
	if interactive && s.personalLooking(key, time.Now()) {
		return `{"ok":false,"note":"Die Person sieht die Antwort gerade selbst; keine Mitteilung nötig."}`
	}
	var prefs pa.Settings
	title := ""
	quiet := false
	if err := s.personalTxn(current, false, func(a *personalAccount) error {
		prefs = a.Settings
		quiet = s.personalQuietNow(a)
		if st.run != nil {
			if i := slices.IndexFunc(a.Tasks, func(t pa.Task) bool { return t.ID == st.run.TaskID }); i >= 0 {
				title = a.Tasks[i].Title
			}
		}
		return nil
	}); err != nil {
		return personalToolError(errors.New("account unavailable"))
	}
	limit := personalNotifyDailyOf(prefs.Notifications)
	if !s.personalNotifyCount(key, limit, time.Now()) {
		return personalToolError(personalModelText(fmt.Sprintf("Tageslimit für Mitteilungen erreicht (%d am Tag); nicht erneut versuchen, nenne es in der Antwort. Daily limit of messages reached", limit)))
	}
	// No content of mails or other foreign data in a push unless the person
	// lets it show (Einstellungen › Mitteilungen).
	body := text
	if (st.foreign != "" || st.ownForeign != "") && !personalShowContent(prefs.Notifications) {
		english := st.english
		if p := prefs.Profile; p != nil && p.Language != "" {
			english = p.Language == "en"
		}
		body = pick(english, "Der Agent hat eine Mitteilung für dich.", "The Agent has a message for you.")
		if title != "" {
			body = pick(english, "Auftrag „"+title+"“: neue Mitteilung des Agenten.", "Task “"+title+"”: a new message of the Agent.")
		}
	}
	p := personalPush{Kind: personalPushMessage, Title: "Agent", Body: body, Link: link, Tag: "personal-agent-message", Chat: interactive, Quiet: quiet}
	if st.run != nil {
		p.RunID = st.run.RunID
	}
	if !s.personalPush(current, p) {
		return `{"ok":false,"note":"Keine Mitteilung möglich."}`
	}
	st.notified++
	s.personalRunKeyAdd(u, st.run, runKey)
	return `{"ok":true,"note":"Mitteilung gesendet."}`
}
