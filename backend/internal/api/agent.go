package api

import (
	"github.com/ra5on/TitanOS/backend/internal/agent"
)

// The KI-Agent (PLAN 44, docs/AGENT.md): chats, projects and runs. A run
// belongs to the backend: it goes on when the page is closed and sends a
// push message when it is done or waits for the person. Runs live in the
// RAM of titand; every step is saved on the data volume, and a run that
// titand did not finish is marked "interrupted" at the next start.

func (s *Server) agentWeb() *agent.Web {
	if s.agentWebFactory != nil {
		return s.agentWebFactory()
	}
	return agent.NewWeb()
}
