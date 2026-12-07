package api

import (
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
	"github.com/ra5on/TitanOS/backend/internal/homeassistant"
)

// The settings of the KI-Agent (PLAN 44) live on the stick in
// system/agent.json, written only when an owner or administrator saves
// them. The name is not assistant.json: api/retired.go removes that file.

const agentSettingsFile = "system/agent.json"

// agentSettings are the settings of the agent. New fields must stay
// optional: older versions ignore them, and a missing field keeps its
// default.
type agentSettings struct {
	Enabled bool   `json:"enabled"`
	Ollama  string `json:"ollama,omitempty"`
	// Source: "" this node's own Ollama, "cluster" the model of the admin
	// node of the cluster (PLAN 47); chats and rights stay here.
	Source string `json:"source,omitempty"`
	// Shared are, on the admin node, the nodes that asked for its model,
	// released or not. Changed only through their own routes.
	Shared []agentShare `json:"shared,omitempty"`
	// Instruction is the owner's top instruction for every chat.
	Instruction string `json:"instruction,omitempty"`
	Model       string `json:"model,omitempty"`
	// ModelNames gives a model a name of the owner's own that the chat
	// shows instead of the model's ("qwen3.8:27b" → "Jarvis"); the model
	// itself is still asked for by its real name (owner 16 Nov 2026).
	ModelNames map[string]string `json:"modelNames,omitempty"`
	// Think is the default thinking level, as the model names it; empty
	// uses the model's default.
	Think string `json:"think,omitempty"`
	// Context is num_ctx; 0 keeps what is set in Ollama.
	Context int `json:"context,omitempty"`
	// KeepAlive: how long Ollama keeps the model loaded after a request
	// ("5m", "30m", "2h", "-1" for always); empty keeps Ollama's own.
	KeepAlive string `json:"keepAlive,omitempty"`
	MaxSteps  int    `json:"maxSteps,omitempty"`
	// Users are the accounts besides owners that may use the agent
	// ("KI-Agent erlaubt" per account). Owners always may.
	Users  []string     `json:"users,omitempty"`
	Policy agent.Policy `json:"policy"`
	// NVRNames lets nvr_events give the names of known faces and plates
	// and the plates read (1.10, owner 17 Nov 2026: only with a switch of
	// its own, off from the factory). Pictures never go to the agent.
	NVRNames  bool             `json:"nvrNames,omitempty"`
	Locations []agent.Location `json:"locations,omitempty"`
	// WeeklyReport sends on Monday what the agent changed in the week.
	WeeklyReport bool `json:"weeklyReport,omitempty"`
	// QuickOff switches the quick commands off (0.95): then every message
	// goes to the model, also "Wohnzimmerlicht an".
	QuickOff bool `json:"quickOff,omitempty"`
	// React lets the agent act on notifications of the NAS as ReactAs.
	React   bool   `json:"react,omitempty"`
	ReactAs string `json:"reactAs,omitempty"`
	// Skills switched off by name of the built-in ones.
	SkillsOff []string `json:"skillsOff,omitempty"`
	// Volume holds the chats; chosen once (the first mounted one) and
	// kept, so that a new volume does not hide them.
	Volume string `json:"volume,omitempty"`
	// Home Assistant: modes per "area:<id>", "domain:<name>" or
	// "entity:<id>"; notify services for messages; Assist.
	HA agentHASettings `json:"homeassistant"`
	// Voice: speech to text with a Whisper service, off by default; Vision:
	// a model of its own for pictures when the main model sees none
	// (PLAN 49, agent_media.go).
	Voice  agentVoice  `json:"voice"`
	Search agentSearch `json:"search"`
	// Provider is an outside provider used instead of the Ollama server
	// (agent_provider.go); empty from the factory.
	Provider agentProvider `json:"provider,omitzero"`
	// MCP are the connections to MCP servers (agent_mcp.go).
	MCP    []agentMCPServer `json:"mcp,omitempty"`
	Vision agentVision      `json:"vision"`
	// NoSnapshots switches off the Btrfs snapshot before changes that
	// can lose data (PLAN 51, agent_snapshot.go); on by default.
	NoSnapshots bool `json:"noSnapshots,omitempty"`
	// Working like an agent (PLAN 55): MaxMinutes ends a run with a report
	// (0: agentDefaultMinutes); AllTools offers every tool at once instead
	// of the core and tools_load; NoDelegate switches off task_delegate.
	MaxMinutes int  `json:"maxMinutes,omitempty"`
	AllTools   bool `json:"allTools,omitempty"`
	NoDelegate bool `json:"noDelegate,omitempty"`
	// MaxRuns is how many chats one account may run at once (1.01, owner
	// 16 Nov 2026): 1 to 4; missing or 0 is no limit, as in 1.00, which
	// older versions read without knowing the field (agent_runs.go).
	MaxRuns int `json:"maxRuns,omitempty"`
	// Code runs Python or sh in a sandbox container (agent_code.go), off by
	// default (decision of the owner 5.11.2026: the middle way).
	Code agentCode `json:"code"`
	// Features are the nine functions of PLAN 54 (agent_features.go), each
	// off by default; changed only through /agent/features.
	Features agentFeatures `json:"features"`
}

// agentCode are the settings of code_run.
type agentCode struct {
	Enabled bool `json:"enabled,omitempty"`
	// Timeout in seconds (0: 60), Memory in MiB (0: 512).
	Timeout int `json:"timeout,omitempty"`
	Memory  int `json:"memory,omitempty"`
}

type agentHASettings struct {
	// Release is the agent's own list of devices it may see and use
	// (decision 5.11.2026), apart from "Geräte für MCP freigeben".
	Release homeassistant.Release `json:"release"`
	// Releases are those of the further connections by their ID (PLAN
	// §45); older versions only know Release, the first connection's.
	Releases map[string]homeassistant.Release `json:"releases,omitempty"`
	Entities map[string]string                `json:"entities,omitempty"`
	Notify   []string                         `json:"notify,omitempty"`
	// NotifyBy and NotifyByCreated are the account that last changed Notify
	// (1.11, Sicherheitsdurchsicht S-24): only its own unattended runs send
	// their answer there in full, others only "fertig". Set by titand,
	// never taken from a request; 1.10 drops them on a save, then the first
	// owner counts, as before (agentHANotify).
	NotifyBy        string    `json:"notifyBy,omitempty"`
	NotifyByCreated time.Time `json:"notifyByCreated,omitzero"`
	Assist          bool      `json:"assist,omitempty"`
	// AssistAs is the account questions from Home Assistant run as.
	AssistAs string `json:"assistAs,omitempty"`
	// PLAN 91: AssistKey is what Home Assistant sends as the API key of its
	// Ollama integration; with one set, the sender's address no longer
	// counts. It never leaves titand with the settings (AssistKeySet says
	// whether there is one). AssistAreas is what a question from Home
	// Assistant may use, per area: "deny", "read" or "change"; an area
	// without an entry has its default (assistDefault).
	AssistKey    string            `json:"assistKey,omitempty"`
	AssistKeySet bool              `json:"assistKeySet,omitempty"`
	AssistAreas  map[string]string `json:"assistAreas,omitempty"`
	// AssistData is what a question from Home Assistant may do with the
	// calendar and the contacts of the account "Assist als" (1.11): "deny"
	// (the default) or "read", never more. A field of its own: 1.10
	// refuses an unknown key in assistAreas when it saves (rollback).
	AssistData map[string]string `json:"assistData,omitempty"`
}

const (
	agentDefaultSteps   = 30
	agentMaxSteps       = 100
	agentDefaultMinutes = 30
	agentMaxMinutes     = 600
)

type agentSettingsState struct {
	mu       sync.Mutex
	loaded   bool
	settings agentSettings
}

func (s *Server) agentSettings() agentSettings {
	env := s.agentEnv()
	a := &s.agentConf
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.loaded {
		var settings agentSettings
		err := env.store.ReadJSON(agentSettingsFile, &settings)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("agent settings not readable", "err", err)
			return agentSettings{}
		}
		a.settings, a.loaded = settings, true
	}
	out := a.settings
	if out.Policy.Preset == "" {
		out.Policy.Preset = agent.PresetStandard
	}
	if out.MaxSteps <= 0 {
		out.MaxSteps = agentDefaultSteps
	}
	if out.MaxMinutes <= 0 {
		out.MaxMinutes = agentDefaultMinutes
	}
	if out.Code.Timeout <= 0 {
		out.Code.Timeout = 60
	}
	if out.Code.Memory <= 0 {
		out.Code.Memory = 512
	}
	return out
}

// agentAllowed reports whether an account may use the agent.
func (s *Server) agentAllowed(user auth.User) bool {
	if user.Name == "" || user.Disabled {
		return false
	}
	// The profile of Home Assistant (PLAN 91) is no account; it exists
	// while an owner or administrator can act for it.
	if user.Name == agent.AssistProfile {
		_, ok := s.assistActor()
		return ok
	}
	if user.Role == auth.RoleOwner {
		return true
	}
	return slices.Contains(s.agentSettings().Users, user.Name)
}
