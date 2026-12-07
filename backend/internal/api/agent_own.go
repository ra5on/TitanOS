package api

import (
	"context"

	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// The agent's own tools: they ask the person, remember, write skills,
// search the web and plan recurring tasks. None of them changes anything
// on the NAS; the web tools are in the area "web" so the policy can switch
// them off or make them ask.

func intSchema(description string, min, max int) map[string]any {
	return map[string]any{"type": "integer", "minimum": min, "maximum": max, "description": description}
}

// searxSearch asks the SearXNG of the settings (tests replace it).
func (s *Server) searxSearch(ctx context.Context, address, query string) ([]agent.SearchResult, error) {
	if s.agentSearx != nil {
		return s.agentSearx(ctx, address, query)
	}
	return agent.SearxSearch(ctx, address, query)
}
