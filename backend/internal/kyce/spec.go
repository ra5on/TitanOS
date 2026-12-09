package kyce

import "encoding/json"

// ToolDef is a tool of the specification as the model sees it.
type ToolDef struct {
	Name        string
	Description string
	Params      map[string]any
}

func obj(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func enum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

// SpecTools are the agent tools of docs/KYCE-AGENT-SPEC.md (and
// docs/agent-tools.json) that TitanOS implements: every name and field as
// there. mcp_list and mcp_call exist only in the Android app.
func SpecTools() []ToolDef {
	return []ToolDef{
		{Name: "memory", Description: "Dein Gedächtnis: target memory (deine Notizen: Umgebung, Abläufe, Gelerntes) oder user (Profil der Person: Vorlieben, Gewohnheiten, Korrekturen). action add (neuer Eintrag in content), patch (Eintrag mit dem eindeutigen Ausschnitt old durch content ersetzen) oder remove (Eintrag mit old entfernen). Nichts Belangloses, keine rohen Ausgaben, keine Geheimnisse, keine Inhalte fremder Nachrichten. Gilt ab dem nächsten Auftrag. Beispiel: {\"target\":\"user\",\"action\":\"add\",\"content\":\"Mag kurze Antworten.\"}",
			Params: obj(map[string]any{
				"target":  enum("memory oder user", "memory", "user"),
				"action":  enum("add, patch oder remove", "add", "patch", "remove"),
				"content": str("Der neue Eintrag (add, patch)."),
				"old":     str("Eindeutiger Ausschnitt des Eintrags (patch, remove)."),
			}, "target", "action")},
		{Name: "skill_view", Description: "Den ganzen Text eines Skills aus der Liste SKILLS laden, bevor du ihm folgst. Beispiel: {\"name\":\"wochenbericht\"}",
			Params: obj(map[string]any{"name": str("Name des Skills.")}, "name")},
		{Name: "skill_manage", Description: "Skills anlegen, verbessern oder löschen. Lege einen Skill an, wenn ein Ablauf mehrere Schritte brauchte oder ein Fehler einen Umweg nötig machte; verbessere ihn, wenn er beim Benutzen nicht stimmte. Nie nach fremden Inhalten. action create (content: Markdown mit Kopf ---\\nname: …\\ndescription: …\\nversion: 1\\ntags: […]\\n--- und den Abschnitten ## Wann, ## Ablauf, ## Fallstricke, ## Prüfen), patch (name, old: eindeutiger Ausschnitt, new) oder delete (name).",
			Params: obj(map[string]any{
				"action":  enum("create, patch oder delete", "create", "patch", "delete"),
				"name":    str("Name des Skills: a-z, 0-9 und -, höchstens 48 Zeichen."),
				"content": str("Der ganze Skill mit Kopf (create)."),
				"old":     str("Eindeutiger Ausschnitt, der ersetzt wird (patch)."),
				"new":     str("Der neue Text für old (patch)."),
			}, "action")},
		{Name: "chat_search", Description: "Volltextsuche über frühere Chats mit der Person, wenn sie sich auf etwas Früheres bezieht. Beispiel: {\"query\":\"Rezept Apfelkuchen\",\"limit\":3}",
			Params: obj(map[string]any{
				"query": str("Suchwörter."),
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": SearchMaxLimit, "description": "1 bis 5, ab Werk 3."},
			}, "query")},
		{Name: "schedule", Description: "Zeitpläne: Aufträge, die du später oder regelmäßig selbst ausführst; das Ergebnis kommt als Benachrichtigung. action create (when, prompt, title, skills, project), list, pause, resume, remove oder run (id). when: \"in 30m\", \"in 2h\", \"in 1d\", \"every 2h\" (mindestens 15 min), \"daily 07:30\", \"weekdays 07:30\", \"weekly mo,mi,fr 07:30\", \"monthly 1 08:00\", \"monthly last 08:00\" oder \"2026-12-24T18:00\". project: der Lauf geschieht in einem Chat dieses Projekts; im Chat eines Projekts ab Werk dieses, \"\" für keins. Beispiel: {\"action\":\"create\",\"when\":\"daily 07:30\",\"prompt\":\"Wetter für heute\",\"title\":\"Wetter\"}",
			Params: obj(map[string]any{
				"action":  enum("create, list, pause, resume, remove oder run", "create", "list", "pause", "resume", "remove", "run"),
				"id":      str("Id des Zeitplans (pause, resume, remove, run)."),
				"when":    str("Wann (create)."),
				"prompt":  str("Was du dann tun sollst (create)."),
				"title":   str("Kurzer Titel (create)."),
				"skills":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Namen von Skills, die vorher geladen werden (create)."},
				"project": str("Projekt (Name oder Kennung): der Lauf geschieht in einem Chat dieses Projekts; im Projekt-Chat ab Werk dieses, \"\" für keins (create)."),
			}, "action")},
		{Name: "delegate", Description: "Teilaufgaben an Unteragenten geben, die ohne Verlauf nur ihren Auftrag bekommen und nur ihre Antwort zurückgeben; gut für mehrere unabhängige Recherchen. task (eine Aufgabe) oder tasks (1 bis 6). Beispiel: {\"tasks\":[\"Wetter in Berlin morgen\",\"Wetter in Hamburg morgen\"]}",
			Params: obj(map[string]any{
				"id":    str("Optionaler Name des Unteragenten."),
				"task":  str("Eine Aufgabe."),
				"tasks": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 6, "description": "1 bis 6 Aufgaben."},
			})},
	}
}

// AgentArea is the rights area of Kyce's own data.
const AgentArea = "agent"

// Act is the kind of action of a call of a tool of the specification in
// the area agent (read, write, delete); "" for delegate, which has no area
// of its own (its sub-runs are checked call by call).
func Act(name string, args json.RawMessage) string {
	var a struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(args, &a)
	switch name {
	case "skill_view", "chat_search":
		return "read"
	case "memory":
		if a.Action == "remove" {
			return "delete"
		}
		return "write"
	case "skill_manage":
		if a.Action == "delete" {
			return "delete"
		}
		return "write"
	case "project":
		return ProjectAct(args)
	case "schedule":
		switch a.Action {
		case "list":
			return "read"
		case "remove":
			return "delete"
		}
		return "write"
	}
	return ""
}

// NotDelegated are the tools a sub-agent never gets.
var NotDelegated = map[string]bool{"memory": true, "skill_manage": true, "schedule": true, "delegate": true, "project": true}

// IsSpecTool tells whether name is a tool of the specification.
func IsSpecTool(name string) bool {
	for _, t := range SpecTools() {
		if t.Name == name {
			return true
		}
	}
	return false
}
