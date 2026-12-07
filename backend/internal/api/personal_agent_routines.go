package api

import (
	"net/http"
	"regexp"
	"strings"
)

// Abläufe of the personal Agent (1.54, PLAN §143 (a)/(b), owner 29.11.2026:
// "Können wir denn noch mehr machen, um das Modell zu unterstützen?"). The
// skills of the archived KI-Agent never reached the personal Agent. Here a
// short procedure per kind of question goes with the question that names
// it – only that one, so a small model reads a few lines, not a manual –
// together with the tools it needs; the rest stays one tools_load away.
// The person sees them under Agent › Einstellungen › Abläufe and may
// switch each off (Settings.RoutinesOff).

type personalRoutine struct {
	ID             string
	Title, TitleEN string
	Words          *regexp.Regexp
	Steps, StepsEN string
	Tools          []string // offered from the first round (where allowed)
	Areas          []string // areas loaded with them
	Plan           bool     // several steps: plan first (§143 (d))
}

var personalRoutines = []personalRoutine{
	{ID: "weather", Title: "Wetter", TitleEN: "Weather",
		Words:   personalAgentWords["weather"],
		Steps:   "1. Ort bestimmen: Postleitzahl oder Ort aus der Frage; sonst der Heimatort aus „Was der Agent über dich weiß“; sonst nachfragen – nie einen Ort annehmen.\n2. weather je Ort einmal aufrufen (zwei Orte: zwei Aufrufe).\n3. Antwort: Ort genau wie in \"place\", dann die Werte für den gefragten Zeitraum, wörtlich aus dem Ergebnis, Quelle Open-Meteo.",
		StepsEN: "1. Find the place: postcode or place of the question; else the home place of the profile; else ask – never assume one.\n2. Call weather once per place.\n3. Answer: the place exactly as in \"place\", then the values of the asked period, literally from the result, source Open-Meteo.",
		Tools:   []string{"weather"}, Areas: []string{"weather"}},
	{ID: "football", Title: "Fußball", TitleEN: "Football",
		Words:   personalAgentWords["sport"],
		Steps:   "1. Liga und Verein aus der Frage; sonst der Verein aus „Was der Agent über dich weiß“.\n2. football aufrufen (team für einen Verein, sonst der ganze Spieltag; \"today\" sagt, welcher Tag heute ist).\n3. Nächstes oder letztes Spiel eines Vereins: next_match bzw. last_match wörtlich (Datum, Anstoß, Gegner, Heim/Auswärts), keinen Spieltag selbst wählen.\n4. Anstoßzeiten und Ergebnisse wörtlich aus dem Ergebnis, nichts umrechnen. Steht das Spiel nicht darin: sagen, nicht raten.",
		StepsEN: "1. League and club of the question; else the club of the profile.\n2. Call football (team for a club, else the whole matchday; \"today\" says which day it is).\n3. Next or last match of a club: next_match or last_match literally (date, kick-off, opponent, home/away), never choose a matchday yourself.\n4. Kick-off times and results literally from the result, convert nothing. If the match is not there: say so, do not guess.",
		Tools:   []string{"football", "web_search", "web_read"}, Areas: []string{"sport", "web"}},
	{ID: "calendar", Title: "Termine", TitleEN: "Appointments",
		Words:   regexp.MustCompile(`(?i)\b(termin|kalender|calendar|meeting|verabredung)`),
		Steps:   "1. Zeitraum aus der Frage in Daten der Zone oben umsetzen.\n2. calendar_search bzw. calendar_free; zum Ändern oder Löschen erst suchen und die id aus dem Ergebnis nehmen.\n3. Termine mit Datum und Uhrzeit wörtlich aus dem Ergebnis nennen; keine Treffer: sagen.",
		StepsEN: "1. Turn the period of the question into dates of the zone above.\n2. calendar_search or calendar_free; to change or delete, search first and take the id of the result.\n3. Name appointments with date and time literally from the result; none: say so.",
		Tools:   []string{"calendar_search", "calendar_free", "calendar_create", "calendar_update", "calendar_delete"}, Areas: []string{"calendar"}},
	{ID: "research", Title: "Recherche und Nachrichten", TitleEN: "Research and news",
		Words:   regexp.MustCompile(`(?i)\b(nachrichten|news|schlagzeile|preis(e)?\b|kostet|öffnungszeit|recherch|vergleich|hintergr|im (internet|netz|web)\b|wer (ist|war|hat|wurde) )`),
		Steps:   "0. Braucht die Frage mehrere Quellen oder Blickwinkel (Vergleich, Hintergrund, „recherchiere“): web_research mit 2–5 Teilfragen, dann aus den Notizen mit Quellen antworten. Sonst:\n1. web_search mit wenigen, genauen Wörtern.\n2. Mindestens die geforderte Zahl an Trefferseiten mit web_read lesen; eine Seite, die nicht antwortet (403, leer), zählt nicht – eine andere lesen.\n3. Stimmen die Seiten überein: Antwort mit den Werten wörtlich und den Quellen. Widersprechen sie sich: bis zu 4 Seiten lesen, sonst den Widerspruch offen nennen.",
		StepsEN: "0. If the question needs several sources or angles (comparison, background, \"research …\"): web_research with 2–5 sub-questions, then answer from the notes with sources. Otherwise:\n1. web_search with few, exact words.\n2. Read at least the required number of result pages with web_read; a page that does not answer (403, empty) does not count – read another.\n3. If they agree: answer with the values literally and the sources. If they contradict: read up to 4 pages, else name the contradiction.",
		Tools:   []string{"web_research", "web_search", "web_read"}, Areas: []string{"web"}, Plan: true},
	{ID: "nas", Title: "NAS prüfen", TitleEN: "Check the NAS",
		Words:   regexp.MustCompile(`(?i)\b(nas\b|zustand|status\b|festplatte|platte|volumes?\b|raid|smart-?werte|auslastung|cpu|ram\b|arbeitsspeicher|nvme|ssds?\b|hdds?\b|laufwerk|datenträger)`),
		Steps:   "1. system_status bzw. storage_overview aufrufen, für Platten disk_tests.\n2. Nur gemessene Werte nennen, mit Einheit; Warnungen zuerst.\n3. Ist etwas auffällig: sagen, wo es in TitanOS steht (Seite), nichts selbst ändern.",
		StepsEN: "1. Call system_status or storage_overview, disk_tests for disks.\n2. Name measured values only, with unit; warnings first.\n3. If something stands out: say where it is in TitanOS (page), change nothing yourself.",
		Tools:   []string{"system_status", "nas_info", "storage_overview", "disk_tests", "notifications"}, Areas: []string{"storage", "system"}},
	{ID: "ping", Title: "Ping und Erreichbarkeit", TitleEN: "Ping and reachability",
		Words:   regexp.MustCompile(`(?i)\b(ping|pinge|anpingen|erreichbar|reachable)`),
		Steps:   "1. Host aus der Frage; geht es um VMs oder Container: erst vm_list bzw. docker_list und die Adresse aus dem Ergebnis nehmen.\n2. ping einmal je Host aufrufen (ein Aufruf sendet schon 4 Pakete).\n3. Gemessene Werte (Verlust, Zeiten) nennen, nichts schätzen.",
		StepsEN: "1. Host of the question; for VMs or containers first vm_list or docker_list and take the address of the result.\n2. Call ping once per host (one call already sends 4 packets).\n3. Name the measured values (loss, times), estimate nothing.",
		Tools:   []string{"ping", "vm_list", "lxc_list", "docker_list", "network_diagnostics"}, Areas: []string{"network", "vms", "docker"}, Plan: true},
}

var personalRoutineByID = func() map[string]*personalRoutine {
	m := map[string]*personalRoutine{}
	for i := range personalRoutines {
		m[personalRoutines[i].ID] = &personalRoutines[i]
	}
	return m
}()

// personalRoutinesFor are the Abläufe a request names, in their order, at
// most two (a question of weather and football gets both).
func personalRoutinesFor(prompt string, off map[string]bool) []*personalRoutine {
	var out []*personalRoutine
	for i := range personalRoutines {
		r := &personalRoutines[i]
		if off[r.ID] || !r.Words.MatchString(prompt) {
			continue
		}
		out = append(out, r)
		if len(out) == 2 {
			break
		}
	}
	return out
}

// personalRoutineText is the part of the system prompt for the Abläufe.
func personalRoutineText(list []*personalRoutine, english bool) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nAblauf für diese Frage:")
	plan := false
	for _, r := range list {
		b.WriteString("\n" + pick(english, r.Title, r.TitleEN) + ":\n" + pick(english, r.Steps, r.StepsEN))
		plan = plan || r.Plan
	}
	if plan {
		b.WriteString("\nBraucht die Frage mehrere Schritte, ruf zuerst plan mit den Schritten auf (kurz, je Schritt ein Satz), dann arbeite sie ab.")
	}
	return b.String()
}

// personalRoutineView is one Ablauf on the settings page, in both
// languages (the page picks).
type personalRoutineView struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	TitleEN string `json:"titleEn"`
	Steps   string `json:"steps"`
	StepsEN string `json:"stepsEn"`
	On      bool   `json:"on"`
}

func (s *Server) personalRoutinesPage(w http.ResponseWriter, r *http.Request) {
	var off map[string]bool
	err := s.personalTxn(currentUser(r), false, func(a *personalAccount) error {
		off = a.Settings.RoutinesOff
		return nil
	})
	out := make([]personalRoutineView, 0, len(personalRoutines))
	for _, rt := range personalRoutines {
		out = append(out, personalRoutineView{ID: rt.ID, Title: rt.Title, TitleEN: rt.TitleEN, Steps: rt.Steps, StepsEN: rt.StepsEN, On: !off[rt.ID]})
	}
	personalRespond(w, out, err)
}
