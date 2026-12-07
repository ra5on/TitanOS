package api

import (
	"github.com/ra5on/TitanOS/backend/internal/agent"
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
