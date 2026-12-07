package api

// Gruppe „Gemeinschaft und Familie“ (PLAN 54-G): Backup-Buddy
// (agent_family54_buddy.go) and Skill-Katalog (agent_family54_catalog.go).
// Each is off by default; switched on, the owner's answers of 54-G are the
// values ab Werk. The Familien-Tagebuch was removed with 0.69 (owner,
// 8.11.2026); its settings ("diary") in agent.json and the accounts'
// features are dropped on the next save, older versions read them as off.

// agentBuddy are the NAS-wide settings of the Backup-Buddy. The partners
// themselves (with the hashes of their tokens and the token this NAS signs
// in with there) are not here but in /config/system/agent-buddy.json,
// changed only by pairing; the page never sends them.
type agentBuddy struct {
	Enabled bool `json:"enabled,omitempty"`
	// Address is how partners reach this NAS (Tailscale name or address,
	// optionally :port). The server listens on buddy.DefaultPort (8752),
	// a fixed port the firewall knows as the service "buddy".
	Address string `json:"address,omitempty"`
	// Volume keeps the backups of the partners (.titanos/buddy/<partner>).
	Volume string `json:"volume,omitempty"`
	// ProtectDays: data of partners younger than this cannot be deleted.
	ProtectDays int `json:"protectDays,omitempty"`
	// Every: weekly (default), daily or monthly, at Weekday and Time.
	Every   string `json:"every,omitempty"`
	Weekday int    `json:"weekday,omitempty"`
	Time    string `json:"time,omitempty"`
	// Probe: monthly (default) or off; ProbeFiles how many samples.
	Probe      string `json:"probe,omitempty"`
	ProbeFiles int    `json:"probeFiles,omitempty"`
}

// agentCatalog switches the Skill-Katalog on. Its skills come from the
// sources of the App-Store (folder skills/), there is nothing else to set.
type agentCatalog struct {
	Enabled bool `json:"enabled,omitempty"`
}

// *Server → *family54
