package api

// What the agent may do and see, for the agent itself (1.10, V2): the tool
// agent_access and the reasons why an area has no tools right now. An
// empty answer must not read as "there is none" when the agent simply may
// not look (export of 17 Nov 2026: "0 Automationen"). Only reads; shows
// the account's own settings, never paths of folder rules or names of
// hidden things.

import (
	"slices"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/toolcatalog"
)

// Where the person changes what the agent may do.
const (
	whereRights   = "Einstellungen › KI-Agent › Rechte"
	whereFolders  = "Einstellungen › KI-Agent › Rechte › Ordner-Regeln"
	whereHA       = "Einstellungen › KI-Agent › Home Assistant"
	whereServices = "Einstellungen › Dienste"
	wherePhotos   = "KI-Agent › Einstellungen › Fotos (Immich)"
	whereAccounts = "Einstellungen › KI-Agent › Konten (role: Einstellungen › Konten)"
)

// Missing says, per area that has no tools for this account now, why –
// a service switched off, no Immich key, no Home Assistant, the role.
// Areas the person forbade say so too. The runner shows it with tools_load.
func (b *agentToolbox) Missing() map[string]string {
	out := map[string]string{}
	have := map[string]bool{}
	for _, t := range b.ordered {
		if b.offered(t) {
			have[t.area] = true
		}
		for _, a := range t.areas {
			if b.offered(t) {
				have[a] = true
			}
		}
	}
	admin := b.user.Role.CanAdminister()
	on := b.s.agentEnv().servicesOn()
	for _, area := range agent.AgentAreas {
		if have[area] {
			continue
		}
		why := ""
		// Calendar and contacts are every account's own (1.11).
		userArea := area == agent.AreaWeb || area == agent.AreaPhotos || area == agent.AreaCode || area == agent.AreaMCP || area == toolcatalog.AreaFiles || area == toolcatalog.AreaSystem || agent.IsDataArea(area) || area == agent.AreaMail
		switch {
		// Mail (1.13): every account's own, with the grant of Mail.
		case area == agent.AreaMail && b.user.Name == agent.AssistProfile:
			why = "Mail is never open to questions from Home Assistant"
		case area == agent.AreaMail && !b.mailOpen():
			why = "reading mail is switched off for the agent (" + whereRights + " › Mail, or the account's own rights in the KI-Agent app)"
		case area == agent.AreaMail && !b.s.agentMailFor(b.session.user.Name):
			why = "Mail is not switched on for this account (Benutzer › Konto › Apps) or has no mailbox yet"
		case b.settings.Policy.AreaMode(area) == agent.ModeDeny:
			why = "forbidden for the agent by the person (" + whereRights + ")"
		case agent.IsDataArea(area) && b.user.Name == agent.AssistProfile && slices.Contains(b.assistWaiting, area):
			why = "waits for the consent of the account " + b.assistActing + ": only it can let questions from Home Assistant read its " + area + ", in its own session (" + whereHA + " › Assist)"
		case agent.IsDataArea(area) && b.user.Name == agent.AssistProfile && b.settings.HA.assistLevel(area) == assistDeny:
			why = "forbidden for questions from Home Assistant (" + whereHA + " › Assist)"
		case agent.IsDataArea(area):
			why = "the data volume is not mounted (Kalender and Kontakte live on it)"
		case !admin && !userArea:
			why = "only for owners and administrators; this account is a user (" + whereAccounts + ")"
		case area == toolcatalog.AreaDocker && !on["docker"]:
			why = "Docker is switched off on this NAS (" + whereServices + ")"
		case area == toolcatalog.AreaVMs && !on["vms"] && !on["lxc"]:
			why = "virtual machines and system containers are switched off on this NAS (" + whereServices + ")"
		case area == toolcatalog.AreaHome:
			why = "Home Assistant is not connected (Einstellungen › Home Assistant)"
		case area == agent.AreaPhotos:
			why = "photos need the person's own Immich key and the app Immich running on this NAS (" + wherePhotos + ")"
		case area == agent.AreaNVR:
			why = "the NVR (cameras) is not set up on this NAS (Programme › NVR)"
		case area == agent.AreaCode:
			why = "running code is switched off (Einstellungen › KI-Agent › Verbindung und Modelle › Code ausführen; needs Docker)"
		case area == agent.AreaMCP:
			why = "no MCP server is connected (Einstellungen › KI-Agent › Verbindungen)"
		case area == agent.AreaWeb:
			why = "web search is switched off (" + whereRights + ")"
		}
		if why != "" {
			out[area] = why
		}
	}
	if admin && on["vms"] && !on["lxc"] {
		out["lxc"] = "system containers (LXC) are switched off on this NAS (" + whereServices + ")"
	}
	if admin && !on["vms"] && on["lxc"] {
		out["vms"] = "virtual machines are switched off on this NAS (" + whereServices + "); system containers are in the area vms"
	}
	return out
}
