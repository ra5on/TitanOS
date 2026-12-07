package api

import (
	"context"
	"net/http"

	"github.com/ra5on/TitanOS/backend/internal/agent"
	"github.com/ra5on/TitanOS/backend/internal/auth"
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

// requireAgent lets an account through that may use the agent.
func (s *Server) requireAgent(next http.HandlerFunc) http.HandlerFunc {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		user := currentUser(r)
		if !s.agentAllowed(user) {
			writeError(w, http.StatusForbidden, "agent_not_allowed", "this account may not use the KI-Agent")
			return
		}
		// PLAN 91: owners and administrators look after the profile of Home
		// Assistant (its chats, memory, instruction, reminders) through the
		// same routes with ?profile=assist: the handlers then work on the
		// profile instead of the account. It keeps the role of who asks.
		if r.URL.Query().Get("profile") == "assist" {
			if !user.Role.CanAdminister() {
				writeError(w, http.StatusForbidden, "forbidden", "owners and administrators only")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), contextKey{}, auth.User{Name: agent.AssistProfile, Role: user.Role}))
		}
		next(w, r)
	})
}
