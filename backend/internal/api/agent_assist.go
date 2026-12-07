package api

import (
	"strings"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// Assist (PLAN 44, Runde 4; PLAN 91): Home Assistant talks to the KI-Agent
// through its built-in Ollama integration, so no integration of our own is
// needed. TitanOS answers the few Ollama routes that integration uses under
// /agent-ollama, only when Assist is switched on. Home Assistant shows who
// it is with the key made here, entered there as the API key of the
// integration (Authorization: Bearer). An installation from before PLAN 91
// has no key: until one is made, the address of the Home Assistant set up
// under Settings › Home Assistant counts, as before.
//
// The integration checks certificates, and TitanOS's own one is self
// signed: /agent-ollama is therefore also answered on the plain HTTP port
// (cmd/titand), and over HTTPS under a name with a valid certificate
// (Tailscale, Let's Encrypt).
//
// A question runs in the profile "Home Assistant" (agent.AssistProfile):
// its own chats, memory, instruction and reminders, apart from every
// account; owners and administrators look after it (?profile=assist). Tools
// run with the rights of the first owner, limited by the general rights of
// the agent and, on top, by what Home Assistant may ask (assist rights
// below). An answer that takes long is cut short and the result follows as
// a message.

// What Home Assistant may use of an area.
const (
	assistDeny   = "deny"
	assistRead   = "read"
	assistChange = "change"
	// Parts of the agent's own area (agent.AreaAgent), set apart here.
	assistAreaMemory = "memory"
	assistAreaPlan   = "plan"
)

// assistDefault is what an area allows until it is set (owner 14.11.2026:
// "nur Home Assistant und Lesen"): devices in Home Assistant, reading the
// state of the NAS, reminders; no files, no internet, no changes.
func assistDefault(area string) string {
	switch area {
	case toolcatalog.AreaHome, assistAreaPlan:
		return assistChange
	case toolcatalog.AreaSystem, toolcatalog.AreaStorage, toolcatalog.AreaBackups, toolcatalog.AreaDocker, assistAreaMemory:
		return assistRead
	}
	return assistDeny
}

// assistLevel is what a question from Home Assistant may use of an area.
// Calendar and contacts (1.11) stand in AssistData: forbidden until the
// person allows reading; more than reading never.
func (h agentHASettings) assistLevel(area string) string {
	if agent.IsDataArea(area) {
		if h.AssistData[area] == assistRead {
			return assistRead
		}
		return assistDeny
	}
	if l, ok := h.AssistAreas[area]; ok {
		return l
	}
	return assistDefault(area)
}

// assistMode narrows the mode the general rights give a tool for a run in
// the profile of Home Assistant: never more than those rights allow.
func (h agentHASettings) assistMode(tool, area, kind, mode string) string {
	if area == agent.AreaAgent {
		switch tool {
		case "memory_save", "skill_save":
			area, kind = assistAreaMemory, agent.KindChange
		case "schedule_create":
			area, kind = assistAreaPlan, agent.KindChange
		case "schedule_list":
			area, kind = assistAreaPlan, agent.KindRead
		case "schedule_delete":
			area, kind = assistAreaPlan, agent.KindChange
		default:
			return mode // asking back, named locations
		}
	}
	if strings.HasPrefix(tool, "note_") || strings.HasPrefix(tool, "notes_") {
		area = assistAreaMemory
	}
	switch h.assistLevel(area) {
	case assistChange:
		return mode
	case assistRead:
		if kind == agent.KindRead {
			return mode
		}
	}
	return agent.ModeDeny
}

// assistActor is the account whose rights a run in the profile of Home
// Assistant has: the one chosen before PLAN 91 if it still administers,
// else the first owner.
func (s *Server) assistActor() (auth.User, bool) {
	env := s.agentEnv()
	if env.users == nil {
		return auth.User{}, false
	}
	for _, name := range []string{s.agentSettings().HA.AssistAs, s.firstOwner()} {
		if u, ok := env.users.Get(name); ok && name != "" && !u.Disabled && u.Role.CanAdminister() && s.agentAllowed(u) {
			return u, true
		}
	}
	return auth.User{}, false
}

// ---------- the page: key, addresses, last request ----------
