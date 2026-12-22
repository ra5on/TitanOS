package api

import (
	"regexp"
	"strings"
)

// mcpExamples are example calls for tools of the layer whose description
// has none, or whose example fits another schema than the one MCP offers
// (contacts_create: the toolbox's full schema, not the agent's short one).
// A small model copies examples: each must pass its tool's own schema
// (TestMCPNodEveryTool, TestMCPExamplesFit).
var mcpExamples = map[string]string{
	"accounts_list":        `{}`,
	"backup_status":        `{}`,
	"backup_check":         `{"job":"tank-taeglich","readData":5,"reason":"Monatliche Prüfung"}`,
	"backup_files":         `{"job":"tank-taeglich","snapshot":"2026-12-01T03:00:00Z","path":"/"}`,
	"backup_restore_files": `{"job":"tank-taeglich","snapshot":"2026-12-01T03:00:00Z","volume":"tank","paths":["/mnt/tank/Dokumente/Rechnung.pdf"],"reason":"Versehentlich gelöscht"}`,
	"backup_schedule":      `{"job":"tank-taeglich","action":"pause","reason":"Umbau am Wochenende"}`,
	"calendar_list":        `{}`,
	"contacts_create":      `{"first":"Anna","last":"Müller","emails":[{"type":"home","value":"anna@example.org"}],"phones":[{"type":"mobile","value":"+49 170 1234567"}]}`,
	"contacts_duplicates":  `{}`,
	"disk_tests":           `{}`,
	"docker_auto_update":   `{"app":"immich","enabled":true,"time":"04:00","reason":"Updates nachts einspielen"}`,
	"docker_auto_updates":  `{}`,
	"docker_list":          `{}`,
	"app_catalog":          `{"query":"notizen"}`,
	"app_catalog_details":  `{"app":"immich"}`,
	"app_install":          `{"app":"immich","templateHash":"templateHash aus app_catalog_details","shares":[{"path":"/data","share":"Fotos"}],"reason":"Fotos sichern"}`,
	"document_edit":        `{"root":"share/Dokumente","path":"Brief.docx","texts":[{"find":"Montag","replace":"Dienstag","count":1}],"reason":"Termin verschoben"}`,
	"file_copy":            `{"root":"share/Fotos","paths":["Urlaub/IMG_0001.jpg"],"toRoot":"share/Archiv","toDir":"Fotos 2026","reason":"Ins Archiv kopieren"}`,
	"file_jobs":            `{}`,
	"files_move":           `{"root":"share/Dokumente","moves":[{"from":"Scan 1.pdf","to":"Rechnungen/Scan 1.pdf"}],"reason":"Rechnungen einsortieren"}`,
	"files_organize":       `{"root":"share/Fotos","path":"Unsortiert","by":"year","date":"taken","extension":"images","reason":"Fotos nach Jahr sortieren"}`,
	"firewall_status":      `{}`,
	"hardware_status":      `{}`,
	"lxc_action":           `{"container":"pihole","action":"restart","reason":"Hängt"}`,
	"lxc_list":             `{}`,
	"network_diagnostics":  `{}`,
	"network_status":       `{}`,
	"plugins_list":         `{}`,
	"shares_list":          `{}`,
	"speedtest":            `{}`,
	"stick_backup":         `{"reason":"Vor dem Update sichern"}`,
	"storage_overview":     `{}`,
	"system_problems":      `{}`,
	"system_status":        `{}`,
	"update_status":        `{}`,
	"ups_status":           `{}`,
	"vm_list":              `{}`,
	"web_research":         `{"question":"Welche Wärmepumpe ist leiser, A oder B?","queries":["Wärmepumpe A Lautstärke dB","Wärmepumpe B Lautstärke dB"]}`,
}

var mcpExampleRE = regexp.MustCompile(`Beispiel: \{.*?\}(\s|$)`)

// withExample puts the example of mcpExamples into a description, in place
// of one that does not fit.
func withExample(name, description string) string {
	ex, ok := mcpExamples[name]
	if !ok {
		return description
	}
	if mcpExampleRE.MatchString(description) {
		return mcpExampleRE.ReplaceAllStringFunc(description, func(m string) string {
			return "Beispiel: " + ex + m[len(strings.TrimRight(m, " \n\t")):]
		})
	}
	return strings.TrimRight(description, " ") + " Beispiel: " + ex
}
