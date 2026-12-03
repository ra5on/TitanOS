package api

import (
	"net/http"
	"slices"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
)

// 1.77 (PLAN §149 decision "Ja, je Konto, ab Werk aus", §150): the personal
// Agent may answer with an external provider (OpenAI or Claude) and its
// tools. An owner or administrator allows it per account (CloudTools in the
// NAS-wide model settings); the account then switches it on in its own
// model settings, with its own key. Ollama stays the default. Everything
// the Agent reads while answering then leaves the NAS – for that account
// and only after both choices.

// personalOpenAIBase is OpenAI's address (tests point it elsewhere).
var personalOpenAIBase = "https://api.openai.com/v1"

// personalCloudClient is the client of the account's cloud provider.
func personalCloudClient(p personalModelProfile, key string) (*agent.Ollama, error) {
	if p.Provider == "claude" {
		return agent.NewClaude(key)
	}
	return agent.NewOpenAI(personalOpenAIBase, key)
}

// personalProviderName is the provider's name as the person reads it.
func personalProviderName(p personalModelProfile) string {
	if p.Provider == "claude" {
		return "Claude (Anthropic)"
	}
	return "OpenAI"
}

// personalCloudToolsAllowed: may this account answer with a provider and
// tools? Only accounts an administrator named, and only while they exist.
func (s *Server) personalCloudToolsAllowed(u auth.User) bool {
	current, ok := s.opts.Users.Get(u.Name)
	if !ok || current.Disabled || personalKey(current) != personalKey(u) {
		return false
	}
	return slices.Contains(s.personalTuningSettings().CloudTools, u.Name)
}

// personalCloudToolsPage lets owners and administrators choose the accounts.
func (s *Server) personalCloudToolsPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var in struct {
			Accounts []string `json:"accounts"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		var names []string
		for _, name := range in.Accounts {
			if _, ok := s.opts.Users.Get(name); !ok {
				writeError(w, http.StatusBadRequest, "personal_agent_tuning_invalid", "unknown account")
				return
			}
			names = append(names, name)
		}
		slices.Sort(names)
		names = slices.Compact(names)
		personalTuningMu.Lock()
		cur := s.personal.tuning
		personalTuningMu.Unlock()
		if cur == nil {
			v := s.personalTuningSettings()
			cur = &v
		}
		next := *cur
		next.CloudTools = names
		if err := s.opts.Store.WriteJSON(personalTuningFile, next); err != nil {
			writeError(w, http.StatusServiceUnavailable, "personal_agent_tuning_unavailable", "the setting could not be saved")
			return
		}
		personalTuningMu.Lock()
		s.personal.tuning = &next
		personalTuningMu.Unlock()
	}
	names := s.personalTuningSettings().CloudTools
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": names})
}
