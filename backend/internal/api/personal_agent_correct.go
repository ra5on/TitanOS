package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// 1.83 (AP A.8, AP I.5): what the model gets back when a call was wrong,
// and when an answer promised a change without making it.

// personalToolInvalid is the answer to a call the tool list or the schema
// refused: the reason and, where the tool has one, an example of the right
// call. personalCallRefused recognises it for the correction rules.
func personalToolInvalid(err error, example string) string {
	text := "the call failed"
	var tool *toolcatalog.ToolError
	switch {
	case errors.As(err, &tool):
		text = tool.Message
	case err != nil && !strings.ContainsAny(strings.ReplaceAll(err.Error(), " / ", " "), "/\\"):
		text = err.Error()
	}
	var out struct {
		Error   string `json:"error"`
		Example string `json:"example,omitempty"`
		Invalid bool   `json:"invalid"`
	}
	out.Error, out.Example, out.Invalid = personalLimitText(text, 600), example, true
	if out.Example != "" {
		out.Error += " – Beispiel eines richtigen Aufrufs / example of a correct call: " + example
	}
	data, _ := json.Marshal(out)
	return string(data)
}

func personalCallRefused(text string) bool {
	return strings.HasPrefix(text, `{"error":`) && strings.HasSuffix(text, `"invalid":true}`)
}

// personalDescExample is the example call at the end of a description
// ("… Beispiel: {…}").
func personalDescExample(desc string) string {
	at := strings.LastIndex(desc, "Beispiel:")
	if at < 0 {
		return ""
	}
	example := strings.TrimSpace(desc[at+len("Beispiel:"):])
	if end := personalJSONEnd(example); end > 0 {
		return example[:end]
	}
	return ""
}

func personalToolExample(offered map[string]*personalModelTool, name string) string {
	if mt := offered[name]; mt != nil {
		return personalDescExample(mt.Description)
	}
	return ""
}

func personalOfferedNames(offered map[string]*personalModelTool) string {
	names := make([]string, 0, len(offered))
	for name := range offered {
		names = append(names, name)
	}
	slices.Sort(names)
	if len(names) > 24 {
		names = append(names[:24], "…")
	}
	return strings.Join(names, ", ")
}

var (
	// personalChangeWords are requests that want something changed: a
	// reminder, an entry, a plan (A.8 (b)) – an action verb, never a time
	// or a noun alone ("Was steht um 8 an?", "Wie viel Speicher ist frei?").
	// Together with an answer that claims a change they make the hint;
	// alone they only count (I.6).
	personalChangeWords = regexp.MustCompile(`(?i)(?:` + personalMonitorIntent + `)|\b(?:erinner(?:e|n|st|t)?\b|trag\w*\b.{0,60}\bein\b|eintragen|leg\w*\b.{0,60}\ban\b|anlegen|plane\s+(?:mir|mich|uns|einen|eine|ein|jeden|täglich)\b|einplanen|notier\w*|merk\s+dir|remind\s+me|schedule\s+(?:a|an|my|me|it|the|daily|every)\b|add\s+(?:a|an|the|my)\b|create\s+(?:a|an|the|my)\b|set\s+up\s+(?:a|an|my)\b|(?:jeden\s+(?:tag|morgen|abend|mittag|werktag|montag|dienstag|mittwoch|donnerstag|freitag|samstag|sonntag)|täglich|wöchentlich|every\s+(?:day|morning|evening|weekday|monday|tuesday|wednesday|thursday|friday|saturday|sunday)|daily)\s+(?:um|ab|at)\s+\d)`)
	// personalClockWords are requests for something at a time or again
	// and again: schedule_create, never a task without an alarm.
	personalClockWords    = regexp.MustCompile(`(?i)(?:\bum\s+\d{1,2}(?:[:.]\d{2})?\b|\b\d{1,2}:\d{2}\b|\bjeden\s+\w+|\btäglich|\bwöchentlich|\bmonatlich|\bstündlich|\bevery\s+\w+|\bdaily\b|\bweekly\b|\bschedule|\beinplan|\bin\s+\d+\s*(?:min|std|stunde|hour)|\bat\s+\d{1,2}(?::\d{2})?\s*(?:am|pm)?\b)`)
	personalCalendarWords = regexp.MustCompile(`(?i)\b(?:termin|kalender|meeting|besprechung|appointment|event|calendar)`)
	personalTaskWords     = regexp.MustCompile(`(?i)\b(?:erinner|aufgabe|todo|to-do|remind|task|trag|leg)`)
	// 1.83 (AP L, found by the fake regression of case 3): "warne mich,
	// wenn …" wants a monitoring rule (AP G). It was no change intent, so
	// a promise without a call ("Wird gleich eingerichtet.") got no
	// correction round, only the note "Nicht ausgeführt".
	personalMonitorWords = regexp.MustCompile(`(?i)` + personalMonitorIntent)
)

// personalMonitorIntent: an imperative to watch something and report –
// never a question ("Wird die CPU überwacht?"). \b of Go is ASCII:
// "überwache" starts after a non-letter instead.
const personalMonitorIntent = `\b(?:warn(?:e)?\s+mich|benachrichtig\w*\s+mich\b.{0,80}\b(?:wenn|sobald|falls)|alarmier\w*\s+mich|warn\s+me|alert\s+me|notify\s+me\s+(?:when|if)|monitor\s+(?:the|my))\b|(?:^|[^\pL])überwache\b`

func personalChangeIntent(prompt string) bool {
	return personalChangeWords.MatchString(prompt)
}

// personalIntentTool is the offered tool the request asks for, or a plain
// "the matching tool" when none of them fits.
func personalIntentTool(prompt string, allowed map[string]bool) string {
	var order []string
	switch {
	case personalMonitorWords.MatchString(prompt):
		order = []string{"monitor_rule_create"}
	case personalClockWords.MatchString(prompt) && !personalCalendarWords.MatchString(prompt):
		order = []string{"schedule_create", "tasks_create"}
	case personalCalendarWords.MatchString(prompt):
		order = []string{"calendar_create", "schedule_create"}
	case personalTaskWords.MatchString(prompt):
		order = []string{"tasks_create", "schedule_create"}
	}
	for _, name := range order {
		if allowed[name] {
			return name
		}
	}
	return "das passende Werkzeug / the matching tool"
}

// personalRetryThink is the thinking level of a retry after a format
// error: "low" where the model has levels, else unchanged (I.7).
func personalRetryThink(think any, levels []string) any {
	if level, ok := think.(string); ok && level != "" && level != "low" && slices.Contains(levels, "low") {
		return "low"
	}
	return think
}

// personalToolSupport reads /api/show: known is false when Ollama listed
// no capabilities at all (versions before the field); a model never has
// none, so an empty list is no proof that it lacks tools.
func personalToolSupport(info agent.ModelInfo) (known, capable bool) {
	if len(info.Capabilities) == 0 {
		return false, false
	}
	return true, slices.Contains(info.Capabilities, "tools")
}

// personalKnownTools are all tool names the Agent of this account has, also
// those not offered in a round: their calls never show as text (A.9).
func (s *Server) personalKnownTools(u auth.User) map[string]bool {
	known := map[string]bool{"plan": true, "tools_load": true, "memory_save": true, "notify_me": true, "schedule_create": true, "task_note_set": true}
	for name := range personalScheduleManageNames {
		known[name] = true
	}
	for name := range personalToolCaps {
		known[name] = true
	}
	for _, mt := range s.personalModelTools(u) {
		known[mt.Name] = true
	}
	return known
}

// personalForgetReads drops the remembered results of reads after a change
// in the same answer (Fehler 6): a list read before the change must not
// answer a read after it. Changes, memory_save and notify_me stay
// remembered, so an echoed copy never acts twice; the one speed test of
// an answer stays too.
func personalForgetReads(ran map[string]string, st *personalTurnState, offered map[string]*personalModelTool) {
	read := func(name string) bool {
		mt := offered[name]
		return mt != nil && !mt.Change && name != "speedtest"
	}
	for key := range ran {
		name, _, _ := strings.Cut(key, " ")
		if read(name) {
			delete(ran, key)
		}
	}
	for key := range st.results {
		if key == "speedtest" {
			continue
		}
		for name := range offered {
			if strings.HasPrefix(key, name+"{") && read(name) {
				delete(st.results, key)
				break
			}
		}
	}
}

// personalTaskArgsTimed: the task itself carries a clock time – a due
// date with a time, or a title or note that is a reminder at a time.
func personalTaskArgsTimed(args json.RawMessage) bool {
	var a struct {
		Title, Notes, Due string
	}
	if json.Unmarshal(args, &a) != nil {
		return false
	}
	if due := strings.TrimSpace(a.Due); len(due) > 10 && strings.ContainsAny(due[10:], "T :") {
		return true
	}
	return personalReminderClockPhrase.MatchString(a.Title + "\n" + a.Notes)
}

// personalClaimsDoneNow is a claim that a change is done already; "wird
// gleich eingetragen" is not one when a proposal stands behind it (A.7).
func personalClaimsDoneNow(answer string) bool {
	for _, sentence := range personalSentences.Split(answer, -1) {
		if !personalClaimImminent.MatchString(sentence) && agent.ClaimsDone(sentence) {
			return true
		}
	}
	return false
}

// personalCallExamples is the block "So rufst du Werkzeuge auf" of the
// system prompt (1.83, I.3): up to four complete calls, each only when its
// tool is offered – a reminder at a time, a daily task, a mail summary and
// a monitoring rule (the last two name tools of later packages and stay
// out until those tools exist and are offered).
func personalCallExamples(offered map[string]*personalModelTool, now time.Time) string {
	var lines []string
	kinds := personalScheduleKinds(offered["schedule_create"])
	if slices.Contains(kinds, personalRemindAction) {
		lines = append(lines, `„Erinnere mich heute um 20:25 an Backups“ → schedule_create {"kind":"remind","title":"Backups","text":"Backups einrichten","when":"`+now.Format(time.DateOnly)+`T20:25"}`)
	}
	if slices.Contains(kinds, "agent") {
		lines = append(lines, `„Prüf jeden Tag um 8 meine Mails und fass die Absender zusammen“ → schedule_create {"kind":"agent","title":"Postfach","prompt":"Fasse die Absender der neuen Mails zusammen","repeat":{"every":"day","times":["08:00"]}}`)
	}
	switch {
	case offered["mail_digest"] != nil:
		lines = append(lines, `„Fass meine Mails seit gestern zusammen“ → mail_digest {"since":"24h","folder":"INBOX"}`)
	case offered["mail_list"] != nil:
		lines = append(lines, `„Fass meine ungelesenen Mails zusammen“ → mail_list {"folder":"INBOX","unread":true}`)
	}
	if offered["monitor_rule_create"] != nil {
		lines = append(lines, `„Warn mich, wenn ein Volume über 90 % voll ist“ → monitor_rule_create {"title":"Volume voll","metric":"disk_used","op":">","threshold":90}`)
	}
	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nSo rufst du Werkzeuge auf – immer über das Werkzeug-Format, nie als JSON im Text; ein Aufruf je Wunsch; Uhrzeiten in der Ortszeit oben:\n")
	for i, line := range lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, line)
	}
	if len(kinds) > 0 {
		b.WriteString("Eine Erinnerung zu einer Uhrzeit ist schedule_create, nie tasks_create (Aufgabe ohne Alarm). Ist die Uhrzeit heute schon vorbei, frag nach, statt auf morgen zu wechseln. Ein Vorschlag ist noch nicht ausgeführt.\n")
	}
	return b.String()
}

// personalScheduleKinds are the kinds schedule_create offers ("remind",
// "agent"), from its schema.
func personalScheduleKinds(mt *personalModelTool) []string {
	if mt == nil {
		return nil
	}
	props, _ := mt.Params["properties"].(map[string]any)
	kind, _ := props["kind"].(map[string]any)
	kinds, _ := kind["enum"].([]string)
	return kinds
}
